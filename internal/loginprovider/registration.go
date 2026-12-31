package loginprovider

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
)

// LoginSetup contains only public registration instructions. It deliberately
// cannot carry an application identifier, tenant, filesystem path or secret.
type LoginSetup struct {
	Provider string `json:"provider"`
	Protocol string `json:"protocol"`
	Callback string `json:"callback"`
	State    string `json:"state"`
}

func privateStat(path string) (os.FileInfo, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(path) || path != canonical || path != filepath.Clean(path) {
		return nil, domain.ErrDenied
	}
	info, err := os.Lstat(path)
	if err != nil || !privateRegular(info) {
		return nil, domain.ErrDenied
	}
	return info, nil
}
func privateRegular(info os.FileInfo) bool {
	return info.Mode() == 0600 && info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func registrationFile(path, origin string) (map[string]registration, error) {
	if !validOrigin(origin) {
		return nil, domain.ErrInvalid
	}
	if path == "" {
		return nil, nil
	}
	data, err := privateFile(path)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	var entries map[string]registration
	if domain.Strict(data, &entries) != nil || len(entries) == 0 || len(entries) > 3 {
		return nil, domain.ErrInvalid
	}
	refs := map[string]bool{path: true}
	for name, r := range entries {
		if !clientID.MatchString(r.ClientID) || r.SecretFile == "" || refs[r.SecretFile] {
			return nil, domain.ErrInvalid
		}
		switch name {
		case "microsoft":
			if !validTenant(r.Tenant) {
				return nil, domain.ErrInvalid
			}
		case "google", "github":
			if r.Tenant != "" {
				return nil, domain.ErrInvalid
			}
		default:
			return nil, domain.ErrInvalid
		}
		refs[r.SecretFile] = true
	}
	return entries, nil
}
func callback(origin, name string) string { return origin + "/api/v1/auth/" + name + "/callback" }

// Inspect opens the operator registration document, never the secret files.
// OAuth and OIDC discovery, consent and token exchanges remain unverified.
func Inspect(path, origin string) ([]LoginSetup, error) {
	entries, err := registrationFile(path, origin)
	if err != nil {
		return nil, err
	}
	result := make([]LoginSetup, 0, 3)
	for _, name := range []string{"github", "google", "microsoft"} {
		provider := LoginSetup{name, "oidc_pkce", callback(origin, name), "registration_required"}
		if name == "github" {
			provider.Protocol = "oauth_app_pkce"
		}
		if r, ok := entries[name]; ok {
			provider.State = "reference_unavailable"
			if info, e := privateStat(r.SecretFile); e == nil && info.Size() > 0 && info.Size() <= 4098 {
				provider.State = "metadata_checked"
			}
		}
		result = append(result, provider)
	}
	return result, nil
}
