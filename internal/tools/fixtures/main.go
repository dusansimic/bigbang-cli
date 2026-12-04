// Command fixtures downloads real pages from bigbang.rs into testdata/fixtures.
//
// It writes a manifest.json that records the request of every fixture, so a
// fake server can route requests to fixture files. It fails when an expected
// page structure is missing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const (
	defaultBase = "https://www.bigbang.rs"
	userAgent   = "bigbang-cli/fixtures"
	// Request limit: one request per second.
	minInterval = time.Second
	timeout     = 30 * time.Second
	maxBody     = 20 << 20
	// Ajax filter values that mean "no price limit".
	priceFromAny = "0"
	priceToAny   = "99999999"
	oldPriceMax  = 12
)

var skuRe = regexp.MustCompile(`(\d+)/?$`)

// Entry describes one saved fixture and the request that produced it.
type Entry struct {
	Name        string              `json:"name"`
	File        string              `json:"file"`
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	Query       map[string][]string `json:"query"`
	RawQuery    string              `json:"raw_query"`
	ContentType string              `json:"content_type"`
	FetchedAt   time.Time           `json:"fetched_at"`
}

type fetcher struct {
	base    string
	outDir  string
	client  *http.Client
	last    time.Time
	entries []Entry
}

func main() {
	base := flag.String("base-url", defaultBase, "site origin")
	out := flag.String("out", filepath.Join("testdata", "fixtures"), "output directory")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	f := &fetcher{
		base:   strings.TrimRight(*base, "/"),
		outDir: *out,
		client: &http.Client{Timeout: timeout},
	}
	if err := run(ctx, f); err != nil {
		log.Fatalf("fixtures: %v", err)
	}
}

func run(ctx context.Context, f *fetcher) error {
	if err := os.MkdirAll(f.outDir, 0o750); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	if _, err := f.save(ctx, "home", "home.html", "/", nil); err != nil {
		return err
	}

	laptopCID, err := f.category(ctx, "category-laptopovi", "/laptopovi")
	if err != nil {
		return err
	}
	if _, err = f.category(ctx, "category-monitori", "/monitori"); err != nil {
		return err
	}
	monitorCID, err := f.readCID("category-monitori.html")
	if err != nil {
		return err
	}
	if _, err = f.save(ctx, "group-laptopovi-i-tableti", "group-laptopovi-i-tableti.html", "/laptopovi-i-tableti", nil); err != nil {
		return err
	}

	if err = f.searches(ctx); err != nil {
		return err
	}
	if err = f.ajax(ctx, laptopCID, monitorCID); err != nil {
		return err
	}
	log.Printf("cids: laptopovi=%s monitori=%s", laptopCID, monitorCID)

	return f.writeManifest()
}

// category saves a category page and returns its cid.
func (f *fetcher) category(ctx context.Context, name, path string) (string, error) {
	if _, err := f.save(ctx, name, name+".html", path, nil); err != nil {
		return "", err
	}
	return f.readCID(name + ".html")
}

func (f *fetcher) readCID(file string) (string, error) {
	doc, err := f.doc(file)
	if err != nil {
		return "", err
	}
	cid, ok := doc.Find("input#cid").First().Attr("value")
	if !ok || cid == "" {
		return "", fmt.Errorf("%s: hidden input#cid not found", file)
	}
	if _, err = strconv.Atoi(cid); err != nil {
		return "", fmt.Errorf("%s: cid %q is not a number", file, cid)
	}
	return cid, nil
}

func (f *fetcher) searches(ctx context.Context) error {
	body, err := f.save(ctx, "search-laptop-p1", "search-laptop-p1.html", "/search", url.Values{"q": {"laptop"}})
	if err != nil {
		return err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("parse search page: %w", err)
	}
	if n := doc.Find("#products a.product[href]").Length(); n == 0 {
		return errors.New("search-laptop-p1: no product cards in #products")
	}
	last, err := lastPage(doc)
	if err != nil {
		return err
	}
	log.Printf("search laptop: last page = %d", last)
	if _, err = f.save(ctx, "search-laptop-last", "search-laptop-last.html", "/search",
		url.Values{"q": {"laptop"}, "page": {strconv.Itoa(last)}}); err != nil {
		return err
	}
	if _, err = f.save(ctx, "search-rtx5070", "search-rtx5070.html", "/search", url.Values{"q": {"rtx 5070"}}); err != nil {
		return err
	}
	if _, err = f.save(ctx, "search-zero", "search-zero.html", "/search", url.Values{"q": {"5070 rtx"}}); err != nil {
		return err
	}
	return nil
}

// lastPage reads the number of the last result page from the pagination.
func lastPage(doc *goquery.Document) (int, error) {
	pageOf := func(href string) int {
		u, err := url.Parse(href)
		if err != nil {
			return 0
		}
		n, err := strconv.Atoi(u.Query().Get("page"))
		if err != nil {
			return 0
		}
		return n
	}
	if href, ok := doc.Find(`a[title="Poslednja strana"]`).First().Attr("href"); ok {
		if n := pageOf(href); n > 1 {
			return n, nil
		}
	}
	maxPage := 0
	doc.Find(".pagination a[href]").Each(func(_ int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		maxPage = max(maxPage, pageOf(href))
	})
	if maxPage < 2 {
		return 0, errors.New("pagination: no last page link found")
	}
	return maxPage, nil
}

type ajaxResponse struct {
	Total json.RawMessage `json:"total"`
	HTML  string          `json:"html"`
}

func (f *fetcher) ajax(ctx context.Context, laptopCID, monitorCID string) error {
	filters := func(cid, from, to string) string {
		return fmt.Sprintf("cid=%s&ctype=c&price_from=%s&price_to=%s", cid, from, to)
	}
	laptopFilters := filters(laptopCID, priceFromAny, priceToAny)

	// Default listing. Its first two cards give the product fixtures.
	resp, err := f.ajaxFixture(ctx, "ajax-laptopovi-default", laptopFilters, "default", 1, true)
	if err != nil {
		return err
	}
	if err = f.products(ctx, resp.HTML); err != nil {
		return err
	}

	steps := []struct {
		name, filters, sort string
		page                int
		wantCards           bool
	}{
		{"ajax-laptopovi-priceasc", laptopFilters, "priceAsc", 1, true},
		{"ajax-laptopovi-brand4", laptopFilters + "&prod[]=4", "default", 1, true},
		{"ajax-laptopovi-page2", laptopFilters, "default", 2, true},
		{"ajax-monitori-default", filters(monitorCID, priceFromAny, priceToAny), "default", 1, true},
		{"ajax-zero", filters(laptopCID, "1", "2"), "default", 1, false},
	}
	for _, s := range steps {
		if _, err = f.ajaxFixture(ctx, s.name, s.filters, s.sort, s.page, s.wantCards); err != nil {
			return err
		}
	}
	return f.oldPrice(ctx, laptopFilters)
}

// oldPrice scans the laptop listing for a page with a card that has an old price.
func (f *fetcher) oldPrice(ctx context.Context, laptopFilters string) error {
	for page := 1; page <= oldPriceMax; page++ {
		body, q, err := f.get(ctx, "/ajax-filter", ajaxQuery(laptopFilters, "default", page))
		if err != nil {
			return err
		}
		var resp ajaxResponse
		if err = json.Unmarshal(body, &resp); err != nil {
			return fmt.Errorf("ajax page %d: %w", page, err)
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(resp.HTML))
		if err != nil {
			return fmt.Errorf("ajax page %d: parse html: %w", page, err)
		}
		if doc.Find(".product__price s").Length() == 0 {
			continue
		}
		log.Printf("old price card found on laptopovi page %d", page)
		return f.record("ajax-laptopovi-oldprice", "ajax-laptopovi-oldprice.json", "/ajax-filter", q, "application/json", body)
	}
	return fmt.Errorf("no <s> inside .product__price in laptopovi pages 1..%d", oldPriceMax)
}

func ajaxQuery(filters, sort string, page int) url.Values {
	return url.Values{
		"filters": {filters},
		"sort_by": {sort},
		"display": {"list"},
		"paged":   {strconv.Itoa(page)},
	}
}

func (f *fetcher) ajaxFixture(ctx context.Context, name, filters, sort string, page int, wantCards bool) (*ajaxResponse, error) {
	body, err := f.save(ctx, name, name+".json", "/ajax-filter", ajaxQuery(filters, sort, page))
	if err != nil {
		return nil, err
	}
	var resp ajaxResponse
	if err = json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", name, err)
	}
	if len(resp.Total) == 0 {
		return nil, fmt.Errorf("%s: field total missing", name)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(resp.HTML))
	if err != nil {
		return nil, fmt.Errorf("%s: parse html: %w", name, err)
	}
	cards := doc.Find("a.product[href]").Length()
	total := strings.Trim(string(resp.Total), `"`)
	switch {
	case wantCards && (cards == 0 || total == "0"):
		return nil, fmt.Errorf("%s: expected cards, got %d cards and total %s", name, cards, total)
	case !wantCards && (cards != 0 || total != "0"):
		return nil, fmt.Errorf("%s: expected 0 hits, got %d cards and total %s", name, cards, total)
	}
	return &resp, nil
}

// products saves the first two products of a card list and their SKU searches.
func (f *fetcher) products(ctx context.Context, cardsHTML string) error {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(cardsHTML))
	if err != nil {
		return fmt.Errorf("parse cards: %w", err)
	}
	hrefs := doc.Find("a.product[href]").Map(func(_ int, s *goquery.Selection) string {
		href, _ := s.Attr("href")
		return href
	})
	if len(hrefs) < 2 {
		return fmt.Errorf("need 2 product cards, found %d", len(hrefs))
	}
	for i, href := range hrefs[:2] {
		u, err := url.Parse(href)
		if err != nil {
			return fmt.Errorf("card href %q: %w", href, err)
		}
		m := skuRe.FindStringSubmatch(u.Path)
		if m == nil {
			return fmt.Errorf("card href %q: no trailing SKU", href)
		}
		n := strconv.Itoa(i + 1)
		log.Printf("product %s: %s sku=%s", n, u.Path, m[1])
		if _, err = f.save(ctx, "product-"+n, "product-"+n+".html", u.Path, nil); err != nil {
			return err
		}
		if _, err = f.save(ctx, "search-sku-"+n, "search-sku-"+n+".html", "/search", url.Values{"q": {m[1]}}); err != nil {
			return err
		}
	}
	return nil
}

// save fetches a page, writes it to a file and records it in the manifest.
func (f *fetcher) save(ctx context.Context, name, file, path string, q url.Values) ([]byte, error) {
	body, q, err := f.get(ctx, path, q)
	if err != nil {
		return nil, err
	}
	ct := "text/html; charset=UTF-8"
	if strings.HasSuffix(file, ".json") {
		ct = "application/json"
	}
	return body, f.record(name, file, path, q, ct, body)
}

func (f *fetcher) record(name, file, path string, q url.Values, ct string, body []byte) error {
	if err := os.WriteFile(filepath.Join(f.outDir, file), body, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	if q == nil {
		q = url.Values{}
	}
	f.entries = append(f.entries, Entry{
		Name: name, File: file, Method: http.MethodGet, Path: path,
		Query: q, RawQuery: q.Encode(), ContentType: ct, FetchedAt: time.Now().UTC(),
	})
	log.Printf("saved %s (%d bytes)", file, len(body))
	return nil
}

// get sends one rate limited GET request.
func (f *fetcher) get(ctx context.Context, path string, q url.Values) ([]byte, url.Values, error) {
	if wait := minInterval - time.Since(f.last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	f.last = time.Now()

	target := f.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("GET %s: %w", target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("GET %s: status %d", target, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", target, err)
	}
	if len(body) == 0 {
		return nil, nil, fmt.Errorf("GET %s: empty body", target)
	}
	return body, q, nil
}

func (f *fetcher) doc(file string) (*goquery.Document, error) {
	fh, err := os.Open(filepath.Join(f.outDir, file))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", file, err)
	}
	defer func() { _ = fh.Close() }()
	doc, err := goquery.NewDocumentFromReader(fh)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	return doc, nil
}

func (f *fetcher) writeManifest() error {
	data, err := json.MarshalIndent(f.entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	data = append(data, '\n')
	if err = os.WriteFile(filepath.Join(f.outDir, "manifest.json"), data, 0o600); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	log.Printf("manifest: %d entries", len(f.entries))
	return nil
}
