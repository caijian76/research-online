package auth

import (
	"testing"
	"time"
)

func TestProxySessionToken(t *testing.T) {
	m, err := New("jwt-secret", "enc-secret")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := m.ProxySessionToken(7, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := m.ParseProxySessionToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != 7 {
		t.Fatalf("expected user 7, got %d", claims.UserID)
	}
	other, err := New("other-secret", "enc-secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.ParseProxySessionToken(tok); err == nil {
		t.Fatal("expected wrong secret to be rejected")
	}
}
