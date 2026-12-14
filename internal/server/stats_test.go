package server

import "testing"

// TestParseStatsJSON checks the parsing of the "xray api statsquery" output:
// counter values may arrive as JSON numbers or as strings.
func TestParseStatsJSON(t *testing.T) {
	data := []byte(`{"stat":[
		{"name":"outbound>>>proxy>>>traffic>>>uplink","value":1024},
		{"name":"outbound>>>proxy>>>traffic>>>downlink","value":"2048"},
		{"name":"inbound>>>mixed>>>traffic>>>uplink","value":0}
	]}`)
	counters, err := parseStatsJSON(data)
	if err != nil {
		t.Fatalf("parseStatsJSON: %v", err)
	}
	if len(counters) != 3 {
		t.Fatalf("counters = %d, want 3", len(counters))
	}
	if counters[0].Value != 1024 || counters[1].Value != 2048 || counters[2].Value != 0 {
		t.Errorf("values = %v, want [1024 2048 0]", counters)
	}
}

// TestBuildStatsView checks the grouping of the raw counters into the
// inbound/outbound/user rows of the stats view.
func TestBuildStatsView(t *testing.T) {
	counters := []namedStat{
		{Name: "outbound>>>proxy>>>traffic>>>uplink", Value: 100},
		{Name: "outbound>>>proxy>>>traffic>>>downlink", Value: 200},
		{Name: "outbound>>>direct>>>traffic>>>uplink", Value: 5},
		{Name: "inbound>>>mixed>>>traffic>>>downlink", Value: 7},
		{Name: "user>>>someone@example.com>>>traffic>>>uplink", Value: 9},
		{Name: "ignored-counter", Value: 1}, // not a traffic counter
	}
	v := buildStatsView("test", counters)
	if len(v.Outbound) != 2 || v.Outbound[0].Tag != "direct" || v.Outbound[0].Uplink != 5 ||
		v.Outbound[1].Tag != "proxy" || v.Outbound[1].Uplink != 100 || v.Outbound[1].Downlink != 200 {
		t.Errorf("outbound rows = %+v", v.Outbound)
	}
	if len(v.Inbound) != 1 || v.Inbound[0].Tag != "mixed" || v.Inbound[0].Downlink != 7 || v.Inbound[0].Uplink != 0 {
		t.Errorf("inbound rows = %+v", v.Inbound)
	}
	if len(v.Users) != 1 || v.Users[0].Tag != "someone@example.com" || v.Users[0].Uplink != 9 {
		t.Errorf("user rows = %+v", v.Users)
	}
}
