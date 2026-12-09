// Package testdb constrains database URLs for destructive integration fixtures.
package testdb

import (
	"fmt"
	"net/url"
	"strings"
)

// DisposableURL admits only the project's isolated Docker service or a
// loopback database explicitly named with the test_ prefix.
func DisposableURL(dsn string) (*url.URL, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, fmt.Errorf("requires a PostgreSQL test URL")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("invalid PostgreSQL test URL options")
	}
	for name := range q {
		if name != "sslmode" && name != "connect_timeout" {
			return nil, fmt.Errorf("unsupported PostgreSQL test URL option")
		}
	}
	host, database := u.Hostname(), strings.TrimPrefix(u.Path, "/")
	loopback := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if (loopback && strings.HasPrefix(database, "test_")) || (host == "postgres" && database == "gateway_e2e") {
		return u, nil
	}
	return nil, fmt.Errorf("requires a disposable loopback test_ database or the isolated gateway_e2e service")
}
