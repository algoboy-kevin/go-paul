package exposition

import (
	"strings"
	"testing"
)

func TestParseReadsFamiliesLabelsAndSeriesCounts(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []Family
	}{
		{
			name: "a gauge with two venues",
			body: `# HELP mm_portfolio_nav_usd gross net asset value
# TYPE mm_portfolio_nav_usd gauge
mm_portfolio_nav_usd{venue="binance"} 1204200
mm_portfolio_nav_usd{venue="hyperliquid"} 801150
`,
			want: []Family{{Name: "mm_portfolio_nav_usd", Type: "gauge", Labels: []string{"venue"}, Series: 2}},
		},
		{
			name: "a counter with two labels, counted once per series",
			body: `# TYPE mm_fills_total counter
mm_fills_total{side="buy",symbol="BTC"} 12
mm_fills_total{side="sell",symbol="BTC"} 9
mm_fills_total{side="buy",symbol="ETH"} 4
`,
			want: []Family{{Name: "mm_fills_total", Type: "counter", Labels: []string{"side", "symbol"}, Series: 3}},
		},
		{
			name: "a histogram is one family, not one per le bucket",
			body: `# TYPE api_request_seconds histogram
api_request_seconds_bucket{handler="/positions",le="0.005"} 12
api_request_seconds_bucket{handler="/positions",le="+Inf"} 1043
api_request_seconds_sum{handler="/positions"} 421.5
api_request_seconds_count{handler="/positions"} 1043
`,
			want: []Family{{Name: "api_request_seconds", Type: "histogram", Labels: []string{"handler"}, Series: 1}},
		},
		{
			name: "a summary is one family too",
			body: `# TYPE quote_seconds summary
quote_seconds{quantile="0.5"} 0.002
quote_seconds{quantile="0.99"} 0.010
quote_seconds_sum 41.2
quote_seconds_count 900
`,
			want: []Family{{Name: "quote_seconds", Type: "summary", Labels: []string{}, Series: 1}},
		},
		{
			name: "a family with no TYPE line is untyped",
			body: `legacy_metric 7
`,
			want: []Family{{Name: "legacy_metric", Type: "untyped", Labels: []string{}, Series: 1}},
		},
		{
			name: "an OpenMetrics counter declared without _total keeps the series name",
			body: `# TYPE api_requests counter
api_requests_total{handler="/health"} 87
`,
			want: []Family{{Name: "api_requests_total", Type: "counter", Labels: []string{"handler"}, Series: 1}},
		},
		{
			name: "a UNIT line is carried through",
			body: `# TYPE order_latency_seconds histogram
# UNIT order_latency_seconds seconds
order_latency_seconds_bucket{venue="binance",le="+Inf"} 3
order_latency_seconds_sum{venue="binance"} 0.7
order_latency_seconds_count{venue="binance"} 3
`,
			want: []Family{{Name: "order_latency_seconds", Type: "histogram", Unit: "seconds", Labels: []string{"venue"}, Series: 1}},
		},
		{
			name: "escaped label values and an exemplar",
			body: `# TYPE note_info gauge
note_info{text="a \"quoted\" value\nwith a newline"} 1 # {trace_id="abc"} 0.1
`,
			want: []Family{{Name: "note_info", Type: "gauge", Labels: []string{"text"}, Series: 1}},
		},
		{
			name: "no series at all is a valid exposition",
			body: "# paul emits nothing yet\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse([]byte(tc.body))
			if err != nil {
				t.Fatalf("Parse() error = %v, want nil", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("Parse() = %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i].Name != tc.want[i].Name || got[i].Type != tc.want[i].Type || got[i].Unit != tc.want[i].Unit || got[i].Series != tc.want[i].Series {
					t.Fatalf("family %d = %+v, want %+v", i, got[i], tc.want[i])
				}
				if strings.Join(got[i].Labels, ",") != strings.Join(tc.want[i].Labels, ",") {
					t.Fatalf("family %d labels = %v, want %v", i, got[i].Labels, tc.want[i].Labels)
				}
			}
		})
	}
}

// TestParseFailsOnAMalformedLine keeps the "silence is not proof" rule honest in
// the other direction: a line paul cannot read is an error, because a skipped
// series would become an absent row.
func TestParseFailsOnAMalformedLine(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "an unquoted label value", body: "mm_x{venue=binance} 1\n"},
		{name: "a sample with no value", body: "mm_x\n"},
		{name: "a value that is not a number", body: "mm_x lots\n"},
		{name: "an unterminated label set", body: "mm_x{venue=\"binance\" 1\n"},
		{name: "a TYPE line with no type", body: "# TYPE mm_x\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.body)); err == nil {
				t.Fatalf("Parse(%q) error = nil, want an error naming the line", tc.body)
			}
		})
	}
}

func TestParseStopsAtTheEndOfAnOpenMetricsStream(t *testing.T) {
	body := `# TYPE mm_x gauge
mm_x 1
# EOF
mm_y 2
`
	got, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}
	for _, f := range got {
		if f.Name == "mm_y" {
			t.Fatal("Parse() read past # EOF")
		}
	}
}
