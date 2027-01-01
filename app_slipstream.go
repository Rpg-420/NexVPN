package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"nexvpn/internal/config"
)

// normalizeSlipstreamInput trims and validates the user-supplied fields for a
// Slipstream DNS tunnel profile.
func normalizeSlipstreamInput(domain, resolver, congestion string) (string, string, string, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return "", "", "", fmt.Errorf("tunnel domain is required (for example t.example.com)")
	}
	resolver = strings.TrimSpace(resolver)
	if resolver == "" {
		resolver = "1.1.1.1:53"
	}
	// Accept a bare IP/host and default the port to 53 so a user can type
	// "1.1.1.1" without knowing the expected host:port form.
	if !strings.Contains(resolver, ":") {
		resolver += ":53"
	}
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

	cfgObj := map[string]interface{}{
		"domain":                 domain,
		"resolver":               resolver,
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
// resolver.
func (a *App) ConnectSlipstream(domain, resolver, congestion string) error {
	prof, err := a.GenerateSlipstreamProfile(domain, resolver, congestion)
	if err != nil {
		return err
	}
	return a.Connect(prof.ID)
}
