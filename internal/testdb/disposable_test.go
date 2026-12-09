package testdb

import "testing"

func TestDisposableURL(t *testing.T) {
	for _, raw := range []string{
		"postgres://postgres@127.0.0.1:55543/test_r5?sslmode=disable",
		"postgres://postgres@[::1]:5432/test_gateway",
		"postgres://gateway_e2e@postgres:5432/gateway_e2e?sslmode=disable",
	} {
		if _, err := DisposableURL(raw); err != nil {
			t.Error(err)
		}
	}
	for _, raw := range []string{
		"postgres://postgres@127.0.0.1:5432/postgres",
		"postgres://postgres@elsewhere:5432/test_r5",
		"postgres://postgres@127.0.0.1:5432/test_r5?host=elsewhere",
		"postgres://postgres@127.0.0.1:5432/test_r5?db%6eame=postgres",
		"postgres://postgres@127.0.0.1:5432/test_r5?sslmode=disable;host=elsewhere",
	} {
		if _, err := DisposableURL(raw); err == nil {
			t.Error("unsafe test URL accepted")
		}
	}
}
