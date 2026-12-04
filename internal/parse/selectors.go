package parse

// All CSS selectors and fixed texts used by the parsers. The site can change
// its markup: fix the selector here and run the fixture tests.
const (
	// Product cards (search and /ajax-filter).
	SelCard          = "a.product[href]"
	SelCardTitle     = ".product__title"
	SelCardImage     = "img[data-lazy-load-src]"
	SelCardBadges    = ".product__badges img[alt]"
	SelCardSummaryAJ = ".product__description"
	SelCardSummary   = ".product__extra"
	SelCardPrice     = ".product__price .price"
	SelPriceOld      = "s"
	SelPriceCurrent  = "span.text-color-alert"
	SelPriceSpan     = "span"
	SelPriceSup      = "sup"
	TextVIP          = "VIP"

	// Search page.
	SelSearchProducts   = "#products"
	SelPagination       = ".pagination"
	SelCurrentPage      = ".current-page"
	SelLastPageLink     = `a[title="Poslednja strana"]`
	SelPaginationLinks  = "a[href]"
	SelAjaxPageLinks    = "a[data-page]"
	AttrDataPage        = "data-page"
	QueryParamPage      = "page"
	SearchNoResultsText = "nije pronadjen nijedan artikl"

	// Home menu.
	SelMenuRoot       = ".categoriesMegaMenu"
	SelMenuBlock      = ".tabContent"
	SelMenuGroupTitle = ".p-title strong"
	SelMenuShowAll    = ".p-title a.link"
	SelMenuChild      = "a.category"
	SelMenuChildTitle = ".category__title"

	// Category page.
	SelCID           = "input#cid"
	SelCategoryTitle = "h1.cat-title"
	SelFilterForm    = "#filters"
	SelFilterGroup   = ".dropdown"
	SelFilterButton  = "button.btn-filter"
	SelFilterInput   = "input[name]"
	SelFilterOption  = ".opt_title"
	SelPriceFrom     = `input[name="price_from"]`
	SelPriceTo       = `input[name="price_to"]`

	// Product page.
	SelProdName         = ".productGrid__sidebar h1"
	SelProdBrand        = ".productGrid__sidebar p.mb-2 a"
	SelProdSKU          = ".pr-rating span"
	TextProdSKUPrefix   = "SKU:"
	SelProdAvailability = ".productGrid__sidebar .iconBlock strong"
	SelProdTableRow     = "table.pr-table tr"
	SelProdDeliveryCost = ".linkBlock__description p"
	TextDeliveryCost    = "troskovi dostave"
	SelProdSpecTable    = "table#prodspec"
	SelProdSpecRow      = "tr"
	SelProdSpecSection  = "td.st"
	SelProdSpecContent  = "td.sc"
	SelAccordion        = ".accordion"
	SelAccordionTrigger = ".accordion__trigger"
	SelAccordionContent = ".accordion__content"
	SelProdImages       = `.gallery__thumbnails a[data-fancybox="product"][href]`
	SelCanonical        = `link[rel="canonical"]`

	// Product page table headers and accordion titles (compared after Fold).
	TextCondition    = "Stanje"
	TextQuantity     = "Raspoloživa količina"
	TextDeliveryTime = "Rok isporuke"
	TextReturnRight  = "Pravo povrata"
	TextWarranty     = "Garancija"
	TextDescription  = "Opis proizvoda"
)
