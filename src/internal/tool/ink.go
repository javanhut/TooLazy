package tool

var drawingTool = Definition{
	Name:        "ink",
	Description: `Persistent drawing above applications. Use items in paint order. Pen smooths points, line joins them, circle takes at and radius, box and arrow take at and to. Text takes at and text. Erase a path with points and width or a rectangle with at and to. Reusing a name replaces that part. Remove names or clear the drawing. Example {"items":[{"kind":"pen","points":[[20,30],[55,40],[90,20]],"name":"curve"}]}.`,
	Schema: map[string]any{"type": "object", "properties": map[string]any{
		"items": map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []any{"kind"}, "properties": map[string]any{
			"kind": map[string]any{"type": "string", "enum": []any{"pen", "line", "circle", "arrow", "box", "text", "erase"}},
			"name": stringProp("Part name"), "at": position("Start or center"), "to": position("End or opposite corner"),
			"points": map[string]any{"type": "array", "items": position("Position")},
			"width":  map[string]any{"type": "number", "description": "Stroke width 0.5–12, eraser 2–80"},
			"radius": map[string]any{"type": "number"}, "color": stringProp("#RRGGBB"), "text": stringProp("Text to write"),
			"font": stringProp("system, serif, mono or an installed font name"), "size": map[string]any{"type": "number"},
		}}},
		"animate": map[string]any{"type": "boolean", "description": "Move a pen tip while drawing. Default true."},
		"remove":  map[string]any{"type": "array", "items": stringProp("Name")},
		"clear":   map[string]any{"type": "boolean"},
	}},
}
