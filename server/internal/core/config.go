// Package core holds what every other package shares: settings, the database, requests and answers,
// and the validation of input. It imports no other package of ours.
package core

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Config comes only from environment variables (see /.env.example).
type Config struct {
	Port         string
	SecretKey    string
	DatabaseURL  string
	DBMaxConns   int
	Tracer       pgx.QueryTracer // sees every query; tests count them
	AllowedHosts []string        // empty: any
	AdminCode    string          // makes a new account an administrator
	UpgradeEmail string
	TrustProxy   bool   // behind a proxy that says who the visitor is
	APIBaseURL   string // the API's public address, as the website shows it
	apiHost      string

	Cloud Cloud
}

// Cloud is the Cloudinary account.
type Cloud struct{ Name, Key, Secret, UploadPrefix string }

func env(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func envList(name string) (out []string) {
	for part := range strings.SplitSeq(os.Getenv(name), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func LoadConfig() (*Config, error) {
	c := &Config{
		Port:         env("PORT", "8000"),
		SecretKey:    env("SECRET_KEY", ""),
		DatabaseURL:  env("DATABASE_URL", ""),
		AllowedHosts: envList("ALLOWED_HOSTS"),
		AdminCode:    env("ADMIN_REGISTRATION_SECRET_CODE", ""),
		UpgradeEmail: env("UPGRADE_CONTACT_EMAIL", "bliznukantonmain@gmail.com"),
		APIBaseURL:   strings.TrimRight(env("API_BASE_URL", ""), "/"),
		Cloud: Cloud{
			Name: env("CLOUDINARY_CLOUD_NAME", ""), Key: env("CLOUDINARY_API_KEY", ""), Secret: env("CLOUDINARY_API_SECRET", ""),
			UploadPrefix: strings.TrimRight(env("CLOUDINARY_UPLOAD_PREFIX", "https://api.cloudinary.com"), "/"),
		},
	}
	trust := strings.ToLower(env("TRUST_PROXY_IP", ""))
	c.TrustProxy = trust == "1" || trust == "true"
	var problems []string
	for name, value := range map[string]string{"SECRET_KEY": c.SecretKey, "DATABASE_URL": c.DatabaseURL} {
		if value == "" {
			problems = append(problems, "set "+name)
		}
	}
	var err error
	if c.DBMaxConns, err = strconv.Atoi(env("DB_MAX_CONNS", "5")); err != nil || c.DBMaxConns < 1 {
		problems = append(problems, "DB_MAX_CONNS must be a positive number")
	}
	if problems != nil {
		return nil, fmt.Errorf("configuration: %s", strings.Join(problems, "; "))
	}
	c.Init()
	return c, nil
}

// Init works out what follows from the settings.
func (c *Config) Init() {
	if u, err := url.Parse(c.APIBaseURL); err == nil {
		c.apiHost = strings.ToLower(u.Host)
	}
}

// hostAllowed says whether a request's Host header is one of ours.
func (c *Config) hostAllowed(host string) bool {
	if len(c.AllowedHosts) == 0 {
		return true
	}
	if i := strings.LastIndexByte(host, ':'); i > strings.LastIndexByte(host, ']') {
		host = host[:i]
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "healthcheck.railway.app" {
		return true
	}
	for _, allowed := range c.AllowedHosts {
		allowed = strings.ToLower(allowed)
		if allowed == "*" || allowed == host || (allowed[0] == '.' && (strings.HasSuffix(host, allowed) || host == allowed[1:])) {
			return true
		}
	}
	return false
}

// APIOnly: the API's own address serves no website, only the API, the admin and the tracker.
func (c *Config) APIOnly(host string) bool {
	return c.apiHost != "" && strings.EqualFold(host, c.apiHost)
}

// ServesAPI: the admin is only at the API's address, when that is known.
func (c *Config) ServesAPI(host string) bool { return c.apiHost == "" || c.APIOnly(host) }
