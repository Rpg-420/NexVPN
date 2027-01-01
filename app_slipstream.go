package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"nexvpn/internal/config"
)

// parseSlipstreamResolvers splits a comma/newline/semicolon separated resolver
// list and normalises each entry to host:port (defaulting the DNS port to 53).
func parseSlipstreamResolvers(resolver string) []string {
	parts := strings.FieldsFunc(strings.TrimSpace(resolver), func(r rune) bool {
		return r == ',' || r == '\n' || r == ';' || r == ' '
	})
	cleaned := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.Contains(p, ":") {
			p += ":53"
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		cleaned = append(cleaned, p)
	}
	if len(cleaned) == 0 {
		cleaned = []string{"1.1.1.1:53"}
	}
	return cleaned
}

// normalizeSlipstreamInput trims and validates the user-supplied fields for a
// Slipstream DNS tunnel profile.
func normalizeSlipstreamInput(domain, resolver, congestion string) (string, string, string, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return "", "", "", fmt.Errorf("tunnel domain is required (for example t.example.com)")
	}
	resolver = strings.Join(parseSlipstreamResolvers(resolver), ",")
	congestion = strings.ToLower(strings.TrimSpace(congestion))
	if congestion != "bbr" {
		congestion = "dcubic"
	}
	return domain, resolver, congestion, nil
}

// GenerateSlipstreamProfile creates or refreshes the Slipstream profile for a
// domain/resolver pair. It is idempotent: the same pair updates the existing
// profile instead of adding duplicates.
func (a *App) GenerateSlipstreamProfile(domain, resolver, congestion string) (*config.Profile, error) {
	if a.store == nil {
		return nil, fmt.Errorf("store not initialized")
	}
	domain, resolver, congestion, err := normalizeSlipstreamInput(domain, resolver, congestion)
	if err != nil {
		return nil, err
	}

	resolvers := parseSlipstreamResolvers(resolver)
	cfgObj := map[string]interface{}{
		"domain":                 domain,
		"resolver":               resolvers[0],
		"resolvers":              resolvers,
		"congestion_control":     congestion,
		"keep_alive_interval_ms": 400,
	}
	cfgBytes, _ := json.Marshal(cfgObj)

	profileName := fmt.Sprintf("Slipstream (%s)", domain)
	for _, existing := range a.store.GetProfilesByCategory(config.CategorySlipstream) {
		if existing.Name == profileName {
			existing.Protocol = config.ProtocolSlipstream
			existing.ConfigContent = string(cfgBytes)
			existing.Server = domain
			existing.Port = 53
			_ = a.store.UpdateProfile(existing)
			p := existing
			return &p, nil
		}
	}

	profile := &config.Profile{
		Name:          profileName,
		Protocol:      config.ProtocolSlipstream,
		Category:      config.CategorySlipstream,
		ConfigContent: string(cfgBytes),
		Server:        domain,
		Port:          53,
		Group:         "DNS Tunnel",
		Description:   "QUIC-over-DNS tunnel (Slipstream)",
	}
	id, err := a.AddProfile(*profile)
	if err != nil {
		return nil, err
	}
	profile.ID = id
	return profile, nil
}

// ConnectSlipstream starts a Slipstream DNS tunnel for the given domain and
// resolver list.
func (a *App) ConnectSlipstream(domain, resolver, congestion string) error {
	prof, err := a.GenerateSlipstreamProfile(domain, resolver, congestion)
	if err != nil {
		return err
	}
	return a.Connect(prof.ID)
}
