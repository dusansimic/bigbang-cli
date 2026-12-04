package mcpserver

const descSearch = `Keyword search in the bigbang.rs shop. Use it when the user names a brand, a model or a product name, for example "iphone 17", "rtx 5070", "logitech mis". Do not use it for questions about specifications or price limits: use categories, facets and browse for those.
Returns a page of 25 items (SKU, name, URL, price in para plus formatted RSD text, badges). If the site finds nothing, the tool tries up to 3 fallback queries and lists them in "hints". Hints can also name a category to browse.
Cost: 1 request per page. A limit above 25 fetches more pages (maximum 4). Up to 3 extra requests if there are no hits.`

const descCategories = `Show the category tree of the shop, or find a category by name. Use it first when you need the slug of a category (for example "monitor" gives "monitori"). Matching ignores diacritics and accepts singular words.
Groups (entries with children) cannot be browsed: use their child categories with facets and browse.
Cost: 0 requests from the cache. 1 request if the cache is empty or older than 24 hours.`

const descFacets = `List the filters of one category: filter groups (brand, RAM, screen size and others) with their option labels, and the price range in RSD. Use it before browse, to learn the exact labels for the "filters" argument of browse.
The category is a slug (laptopovi), a bigbang.rs URL, or a name. Groups are not allowed.
Cost: 0 requests from the cache. 1 request the first time for a category (cached 24 hours).`

const descBrowse = `List the products of one category with filters, a price range and a sort order. Prefer this tool for questions about specifications, price limits and "cheapest" or "newest" products. The "total" field is the exact number of matching products.
Use filters as "Group=Option" with labels from the facets tool, for example "Proizvođač=ASUS". Same group means OR, different groups mean AND. Sorts: price-asc, price-desc, new, name, default. Prices (min_price, max_price) are whole dinars.
Cost: 1 request per page of 25 items, plus 1 request if the category filters are not cached.`

const descProduct = `Show the details of one product: price, stock, delivery, warranty and full specifications by section. Use it when the user asks about one product, for example stock or exact specifications. Give a SKU (digits) or a bigbang.rs product URL.
The price comes from one extra request. Set no_price to skip it.
Cost: 2 requests (1 with no_price).`

const descCompare = `Compare 2 to 6 products side by side. Specifications are aligned by key. Rows with "differs": true are the differences; focus on them. Give SKUs or bigbang.rs product URLs, for example from browse results.
Cost: 2 requests per product (maximum 12), at most 2 in parallel. For a quick price comparison, the items of browse already have prices: do not call compare for that.`
