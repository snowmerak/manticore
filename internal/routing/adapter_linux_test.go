package routing

import (
	"net/netip"
	"testing"
)

func TestLinuxRoutes(t *testing.T) {
	routes, err := parseRoutes([]byte(`[{"dst":"default"},{"dst":"198.19.2.0/24"},{"dst":"198.19.0.1","type":"local"}]`))
	if err != nil || !conflicts(routes, source) || !conflicts(routes, netip.MustParseAddr("198.19.2.3")) || conflicts(routes, netip.MustParseAddr("198.19.1.1")) {
		t.Fatal(routes, err)
	}
	if _, err = parseRoutes([]byte(`[{"dst":"bad"}]`)); err == nil {
		t.Fatal("invalid route accepted")
	}
}
