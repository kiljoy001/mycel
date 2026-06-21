package browser

import "testing"

func TestCSSRenderingExtensive(t *testing.T) {
	cases := []TestCase{
		{
			Name: "flex_space_between_positions",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;justify-content:space-between;} #a,#b{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(250), Y: intPtr(0)},
			},
		},
		{
			Name: "flex_align_items_center_vertical",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;height:200px;align-items:center;} #a{width:50px;height:40px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 40, X: intPtr(0), Y: intPtr(80)},
			},
		},
		{
			Name: "padding_shorthand_offsets_child",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;padding:10px;} #a{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(10), Y: intPtr(10)},
			},
		},
		{
			Name: "padding_longhand_overrides_shorthand",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;padding:10px;padding-left:30px;} #a{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(30), Y: intPtr(10)},
			},
		},
		{
			Name: "margin_left_affects_item_position",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:240px;} #a{width:50px;height:20px;margin-left:20px;} #b{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(20), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(70), Y: intPtr(0)},
			},
		},
		{
			Name: "display_none_skips_layout_space",
			Html: `<html><body><div id="c"><div id="a"></div><div id="skip"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;} #a,#skip,#b{width:100px;height:20px;} #skip{display:none;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 100, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 100, Height: 20, X: intPtr(100), Y: intPtr(0)},
			},
		},
		{
			Name: "gap_row_layout",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;gap:16px;} #a,#b{width:40px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 20, X: intPtr(56), Y: intPtr(0)},
			},
		},
		{
			Name: "inline_flex_is_flex_container",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:inline-flex;width:180px;} #a,#b{width:60px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 60, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 60, Height: 20, X: intPtr(60), Y: intPtr(0)},
			},
		},
		{
			Name: "flex_wrap_moves_third_item_to_next_line",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div><div id="d"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:100px;flex-wrap:wrap;} #a,#b,#d{width:40px;height:10px;flex-shrink:0;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 10, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 10, X: intPtr(40), Y: intPtr(0)},
				"d": {Width: 40, Height: 10, X: intPtr(0), Y: intPtr(10)},
			},
		},
		{
			Name: "flex_grow_distribution_fixed_total_width",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;} #a{width:0;flex-grow:1;height:20px;} #b{width:0;flex-grow:2;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 100, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 200, Height: 20, X: intPtr(100), Y: intPtr(0)},
			},
		},
		{
			Name: "min_and_max_width_constraints",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:400px;} #a{width:200px;max-width:120px;height:20px;} #b{width:40px;min-width:80px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 120, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 80, Height: 20, X: intPtr(120), Y: intPtr(0)},
			},
		},
		{
			Name: "align_self_overrides_align_items",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;height:200px;align-items:flex-start;} #a{width:50px;height:40px;align-self:flex-end;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 40, X: intPtr(0), Y: intPtr(160)},
			},
		},
		{
			Name: "viewport_units_width_height",
			Html: `<html><body><div id="v"></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #v{width:10vw;height:10vh;}`,
			Expected: map[string]ExpectedDim{
				"v": {Width: 128, Height: 108, X: intPtr(0), Y: intPtr(0)},
			},
		},
		{
			Name: "flex_basis_percentages",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;} #a{flex-basis:50%;height:20px;} #b{flex-basis:25%;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 100, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(100), Y: intPtr(0)},
			},
		},
		{
			Name: "gap_column_layout",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;flex-direction:column;height:200px;gap:14px;} #a,#b{width:40px;height:10px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 10, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 10, X: intPtr(0), Y: intPtr(24)},
			},
		},
		{
			Name: "gap_adds_on_top_of_existing_margin",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;gap:10px;} #a{width:40px;height:10px;} #b{width:40px;height:10px;margin-left:5px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 10, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 10, X: intPtr(55), Y: intPtr(0)},
			},
		},
		{
			Name: "justify_content_center_row",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;justify-content:center;} #a,#b{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(100), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(150), Y: intPtr(0)},
			},
		},
		{
			Name: "justify_content_flex_end_row",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;justify-content:flex-end;} #a,#b{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(200), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(250), Y: intPtr(0)},
			},
		},
		{
			Name: "justify_content_space_around_row",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:300px;justify-content:space-around;} #a,#b{width:50px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 20, X: intPtr(50), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(200), Y: intPtr(0)},
			},
		},
		{
			Name: "align_items_flex_end_positions_child_bottom",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;height:120px;align-items:flex-end;} #a{width:50px;height:40px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 50, Height: 40, X: intPtr(0), Y: intPtr(80)},
			},
		},
		{
			Name: "column_justify_content_center",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;flex-direction:column;height:200px;} #a,#b{width:40px;height:20px;} #c{justify-content:center;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(80)},
				"b": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(100)},
			},
		},
		{
			Name: "column_justify_content_space_between",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;flex-direction:column;height:200px;justify-content:space-between;} #a,#b{width:40px;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(180)},
			},
		},
		{
			Name: "percentage_widths_in_row",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;} #a{width:50%;height:20px;} #b{width:25%;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 100, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 50, Height: 20, X: intPtr(100), Y: intPtr(0)},
			},
		},
		{
			Name: "container_query_inline_width_unit",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;container-type:inline-size;width:1000px;} #a{width:10cqw;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 100, Height: 20, X: intPtr(0), Y: intPtr(0)},
			},
		},
		{
			Name: "container_query_block_height_unit",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;container-type:size;width:800px;height:500px;} #a{width:40px;height:10cqh;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 50, X: intPtr(0), Y: intPtr(0)},
			},
		},
		{
			Name: "min_height_constraint_applies",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;} #a{width:40px;height:20px;min-height:70px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 70, X: intPtr(0), Y: intPtr(0)},
			},
		},
		{
			Name: "max_height_constraint_applies",
			Html: `<html><body><div id="c"><div id="a"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;width:200px;} #a{width:40px;height:200px;max-height:80px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 80, X: intPtr(0), Y: intPtr(0)},
			},
		},
		{
			Name: "column_margin_top_affects_next_item_position",
			Html: `<html><body><div id="c"><div id="a"></div><div id="b"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} #c{display:flex;flex-direction:column;height:200px;} #a{width:40px;height:20px;} #b{width:40px;height:20px;margin-top:10px;}`,
			Expected: map[string]ExpectedDim{
				"a": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(0)},
				"b": {Width: 40, Height: 20, X: intPtr(0), Y: intPtr(30)},
			},
		},
		{
			Name: "nested_percentage_widths_compounding",
			Html: `<html><body><div id="parent"><div id="child"></div></div></body></html>`,
			Css:  `*{margin:0;padding:0;} body{width:1280px;} #parent{width:50%;height:100px;} #child{width:90%;height:20px;}`,
			Expected: map[string]ExpectedDim{
				"parent": {Width: 640, Height: 100, X: intPtr(0), Y: intPtr(0)},
				"child":  {Width: 576, Height: 20, X: intPtr(0), Y: intPtr(0)},
			},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			runComplianceTest(t, tc)
		})
	}
}

func intPtr(v int) *int {
	return &v
}
