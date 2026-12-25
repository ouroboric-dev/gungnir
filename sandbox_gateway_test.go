package gungnir

import (
	"strings"
	"testing"
)

func TestGatewayIsValidated(t *testing.T) {
	// The forms are ModelServer's, so its table of values is the gateway's too.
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
			s.Gateway = &tt.gateway
			err := s.Validate()
			if (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tt.ok)
			}
			if err != nil && !strings.Contains(err.Error(), "gateway") {
				t.Errorf("Validate() = %q, want it to name the gateway", err)
			}
		})
	}
	s := specWithServices()
	s.Models = &ModelServer{Network: "ygg-models", Name: "gate", Port: 8080}
	s.Gateway = &Gateway{Network: "ygg-gw", Name: "gateway", Port: 8080}
	if err := s.Validate(); err != nil {
		t.Errorf("a gateway beside the model server and a service: %v", err)
	}
}

func TestGatewaySharesNoName(t *testing.T) {
	bad := map[string]func(*SandboxSpec){
		"the model server's network": func(s *SandboxSpec) { s.Gateway.Network = s.Models.Network },
		"the model server's name":    func(s *SandboxSpec) { s.Gateway.Name = s.Models.Name },
		"a service with its name":    func(s *SandboxSpec) { s.Services[0].Name = s.Gateway.Name },
		"a service named as the model server": func(s *SandboxSpec) {
			s.Services[0].Name = s.Models.Name
		},
	}
	for name, change := range bad {
		t.Run(name, func(t *testing.T) {
			s := specWithServices()
			s.Models = &ModelServer{Network: "ygg-models", Name: "gate", Port: 8080}
			s.Gateway = &Gateway{Network: "ygg-gw", Name: "gateway", Port: 8080}
			change(&s)
			if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "gateway") {
				t.Fatalf("Validate() = %v, want an error that names the gateway", err)
			}
		})
	}
	// Without a gateway, a spec is judged as before.
	s := specWithServices()
	s.Models = &ModelServer{Network: "ygg-models", Name: s.Services[0].Name, Port: 8080}
	if err := s.Validate(); err != nil {
		t.Errorf("no gateway: %v", err)
	}
}
