package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"nexvpn/internal/config"
)

// normalizeMasterDNSInput validates the fields of a MasterDnsVPN profile.
func normalizeMasterDNSInput(domain string, method int, key string, resolvers string) (string, int, string, []string, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return "", 0, "", nil, fmt.Errorf("tunnel domain is required (for example v.example.com)")
	}
	if method < 0 || method > 5 {
		return "", 0, "", nil, fmt.Errorf("encryption method must be between 0 and 5")
	}
	key = strings.TrimSpace(key)
	if method != 0 && key == "" {
		return "", 0, "", nil, fmt.Errorf("encryption key is required for the selected encryption method")
	}
	resolverList := parseSlipstreamResolvers(resolvers)
	if len(resolverList) == 1 && resolverList[0] == "1.1.1.1:53" {
		resolverList = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}
	return domain, method, key, resolverList, nil
}

// GenerateMasterDNSProfile creates or refreshes a MasterDnsVPN DNS tunnel
// profile. It is idempotent per tunnel domain.
func (a *App) GenerateMasterDNSProfile(domain string, method int, key string, resolvers string) (*config.Profile, error) {
	if a.store == nil {
		return nil, fmt.Errorf("store not initialized")
	}
	domain, method, key, resolverList, err := normalizeMasterDNSInput(domain, method, key, resolvers)
	if err != nil {
		return nil, err
	}

	cfgObj := map[string]interface{}{
		"domain":            domain,
		"encryption_method": method,
		"encryption_key":    key,
		"resolvers":         resolverList,
	}
	cfgBytes, _ := json.Marshal(cfgObj)

	profileName := fmt.Sprintf("MasterDnsVPN (%s)", domain)
	for _, existing := range a.store.GetProfilesByCategory(config.CategoryMasterDNS) {
		if existing.Name == profileName {
			existing.Protocol = config.ProtocolMasterDNS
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
		Protocol:      config.ProtocolMasterDNS,
		Category:      config.CategoryMasterDNS,
		ConfigContent: string(cfgBytes),
		Server:        domain,
		Port:          53,
		Group:         "DNS Tunnel",
		Description:   "ARQ-over-DNS tunnel (MasterDnsVPN)",
	}
	id, err := a.AddProfile(*profile)
	if err != nil {
		return nil, err
	}
	profile.ID = id
	return profile, nil
}

// ConnectMasterDNS starts a MasterDnsVPN DNS tunnel.
func (a *App) ConnectMasterDNS(domain string, method int, key string, resolvers string) error {
	prof, err := a.GenerateMasterDNSProfile(domain, method, key, resolvers)
	if err != nil {
		return err
	}
	return a.Connect(prof.ID)
}
