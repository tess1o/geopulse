package oidc

import "time"

// providerResponse is a provider as administrators see it: without the secret.
type providerResponse struct {
	Name                 string     `json:"name"`
	DisplayName          string     `json:"displayName"`
	Enabled              bool       `json:"enabled"`
	ClientID             string     `json:"clientId"`
	HasClientSecret      bool       `json:"hasClientSecret"`
	DiscoveryURL         string     `json:"discoveryUrl"`
	Icon                 *string    `json:"icon"`
	Scopes               string     `json:"scopes"`
	Source               string     `json:"source"` // DATABASE or ENVIRONMENT
	HasEnvironmentConfig bool       `json:"hasEnvironmentConfig"`
	MetadataValid        bool       `json:"metadataValid"`
	MetadataCachedAt     *time.Time `json:"metadataCachedAt"`
	CreatedAt            *time.Time `json:"createdAt"` // never known, as in Java
	UpdatedAt            *time.Time `json:"updatedAt"`
}

func (s *Service) response(p *provider) providerResponse {
	source := "ENVIRONMENT"
	if p.stored() {
		source = "DATABASE"
	}
	return providerResponse{Name: p.Name, DisplayName: p.DisplayName, Enabled: p.Enabled, ClientID: p.ClientID, HasClientSecret: p.Secret != "", DiscoveryURL: p.DiscoveryURL,
		Icon: optional(p.Icon), Scopes: p.Scopes, Source: source, HasEnvironmentConfig: s.fromEnvironment(p.Name), MetadataValid: p.Valid, MetadataCachedAt: p.CachedAt}
}

type testResponse struct {
	Success       bool    `json:"success"`
	Code          *string `json:"code"`
	Detail        *string `json:"detail"`
	Authorization *string `json:"authorizationEndpoint"`
	Token         *string `json:"tokenEndpoint"`
	Userinfo      *string `json:"userinfoEndpoint"`
	Keys          *string `json:"jwksUri"`
	Issuer        *string `json:"issuer"`
	ErrorType     *string `json:"errorType"`
	ErrorDetails  *string `json:"errorDetails"`
}
