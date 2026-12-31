package gungnir

import (
	"strings"
	"testing"
)

func TestGatewayIsValidated(t *testing.T) {
	tests := []struct {
		name    string
		gateway Gateway
		ok      bool
	}{
		{"valid", Gateway{Network: "ygg-gw", Name: "gateway", Port: 8080}, true},
		{"bad name", Gateway{Network: "ygg-gw", Name: "Gate\nx", Port: 8080}, false},
		{"empty name", Gateway{Network: "ygg-gw", Name: "", Port: 8080}, false},
		{"bad network", Gateway{Network: "-gw; rm", Name: "gateway", Port: 8080}, false},
		{"empty network", Gateway{Network: "", Name: "gateway", Port: 8080}, false},
		{"dotted name", Gateway{Network: "ygg-gw", Name: "api.anthropic.com", Port: 8080}, false},
		{"trailing dot", Gateway{Network: "ygg-gw", Name: "a.", Port: 8080}, false},
		{"underscore name", Gateway{Network: "ygg-gw", Name: "a_b", Port: 8080}, false},
		{"an address as a number", Gateway{Network: "ygg-gw", Name: "3232235777", Port: 8080}, false},
		{"an address in hex", Gateway{Network: "ygg-gw", Name: "0x7f000001", Port: 8080}, false},
		{"digit first", Gateway{Network: "ygg-gw", Name: "1a", Port: 8080}, false},
		{"one letter", Gateway{Network: "ygg-gw", Name: "g", Port: 8080}, true},
		{"digit last", Gateway{Network: "ygg-gw", Name: "gateway-2", Port: 8080}, true},
		{"dash first", Gateway{Network: "ygg-gw", Name: "-a", Port: 8080}, false},
		{"dash last", Gateway{Network: "ygg-gw", Name: "a-", Port: 8080}, false},
		{"name of 64", Gateway{Network: "ygg-gw", Name: strings.Repeat("a", 64), Port: 8080}, false},
		{"name of 63", Gateway{Network: "ygg-gw", Name: strings.Repeat("a", 63), Port: 8080}, true},
		{"name newline", Gateway{Network: "ygg-gw", Name: "gateway\n", Port: 8080}, false},
		{"dotted network", Gateway{Network: "ygg.gw_1", Name: "gateway", Port: 8080}, true},
		{"network newline", Gateway{Network: "ygg\n", Name: "gateway", Port: 8080}, false},
		{"port 1", Gateway{Network: "ygg-gw", Name: "gateway", Port: 1}, true},
		{"port 65535", Gateway{Network: "ygg-gw", Name: "gateway", Port: 65535}, true},
		{"port -1", Gateway{Network: "ygg-gw", Name: "gateway", Port: -1}, false},
		{"port 0", Gateway{Network: "ygg-gw", Name: "gateway", Port: 0}, false},
		{"port too high", Gateway{Network: "ygg-gw", Name: "gateway", Port: 65536}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := validSpec()
			s.Gateways = []Gateway{tt.gateway}
			err := s.Validate()
			if (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tt.ok)
			}
			if err != nil && !strings.Contains(err.Error(), "gateway") {
				t.Errorf("Validate() = %q, want it to name the gateway", err)
			}
		})
	}
}

// threeGateways is a sandbox with a service and the gateways of three endpoints. Two may stand on one port.
func threeGateways() SandboxSpec {
	s := specWithServices()
	s.Gateways = []Gateway{
		{Network: "ygg-gw", Name: "gateway-claude", Port: 8443},
		{Network: "ygg-gw", Name: "gateway-openrouter", Port: 8443},
		{Network: "ygg-gw", Name: "gateway-mine", Port: 9000},
	}
	return s
}

func TestAListOfGateways(t *testing.T) {
	if err := threeGateways().Validate(); err != nil {
		t.Errorf("three gateways beside a service: %v", err)
	}
	if err := specWithServices().Validate(); err != nil {
		t.Errorf("no gateway: %v", err)
	}
	bad := map[string]struct {
		change func(*SandboxSpec)
		want   string
	}{
		"two with one name":    {func(s *SandboxSpec) { s.Gateways[2].Name = "gateway-claude" }, "two gateways have the name \"gateway-claude\""},
		"two networks":         {func(s *SandboxSpec) { s.Gateways[2].Network = "ygg-models" }, "the gateways are on two networks, \"ygg-gw\" and \"ygg-models\""},
		"the first's service":  {func(s *SandboxSpec) { s.Gateways[0].Name = "postgres" }, "service postgres has the name of a gateway"},
		"the last's service":   {func(s *SandboxSpec) { s.Gateways[2].Name = "postgres" }, "service postgres has the name of a gateway"},
		"the work container":   {func(s *SandboxSpec) { s.Gateways[2].Name = "work" }, "gateway name \"work\" is taken"},
		"the firewall":         {func(s *SandboxSpec) { s.Gateways[0].Name = "fw" }, "gateway name \"fw\" is taken"},
		"the machine itself":   {func(s *SandboxSpec) { s.Gateways[1].Name = "localhost" }, "gateway name \"localhost\" is taken"},
		"a bad one at the end": {func(s *SandboxSpec) { s.Gateways[2].Port = 0 }, "gateway port 0"},
	}
	for name, tt := range bad {
		t.Run(name, func(t *testing.T) {
			s := threeGateways()
			tt.change(&s)
			if err := s.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() = %v, want an error with %q", err, tt.want)
			}
		})
	}
}
