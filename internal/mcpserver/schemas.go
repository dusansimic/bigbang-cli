package mcpserver

// The SDK cannot infer the output schema of model.Category: the type refers to
// itself through Children. These two schemas are written by hand. A test checks
// them against real results.

var categoryDef = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"slug":     map[string]any{"type": "string"},
		"name":     map[string]any{"type": "string"},
		"url":      map[string]any{"type": "string"},
		"parent":   map[string]any{"type": "string", "description": "slug of the parent group"},
		"id":       map[string]any{"type": "integer", "description": "site category id; 0 or missing for a group"},
		"children": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/category"}},
	},
	"required": []string{"slug", "name", "url"},
}

func nullableArray(items any) map[string]any {
	return map[string]any{"type": []string{"array", "null"}, "items": items}
}

var categoriesOutputSchema = map[string]any{
	"type":  "object",
	"$defs": map[string]any{"category": categoryDef},
	"properties": map[string]any{
		"count":      map[string]any{"type": "integer", "description": "number of distinct categories"},
		"categories": nullableArray(map[string]any{"$ref": "#/$defs/category"}),
		"hints":      nullableArray(map[string]any{"type": "string"}),
	},
	"required": []string{"count", "categories"},
}

var facetsOutputSchema = map[string]any{
	"type":  "object",
	"$defs": map[string]any{"category": categoryDef},
	"properties": map[string]any{
		"category":  map[string]any{"$ref": "#/$defs/category"},
		"price_min": map[string]any{"type": "integer", "description": "lowest price in RSD"},
		"price_max": map[string]any{"type": "integer", "description": "highest price in RSD"},
		"facets": nullableArray(map[string]any{
			"type": "object",
			"properties": map[string]any{
				"param": map[string]any{"type": "string"},
				"label": map[string]any{"type": "string"},
				"options": nullableArray(map[string]any{
					"type": "object",
					"properties": map[string]any{
						"value": map[string]any{"type": "string"},
						"label": map[string]any{"type": "string", "description": "use this label in browse filters"},
					},
					"required": []string{"value", "label"},
				}),
			},
			"required": []string{"param", "label", "options"},
		}),
		"fetched_at": map[string]any{"type": "string"},
	},
	"required": []string{"category", "price_min", "price_max", "facets", "fetched_at"},
}
