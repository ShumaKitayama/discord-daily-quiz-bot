package discord

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClientRoleAndMemberOps(t *testing.T) {
	var methods, paths []string
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		paths = append(paths, r.URL.Path)
		body := `{}`
		if r.Method == http.MethodGet {
			body = `{"roles":["R1","R2"]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})
	c := NewClient("TOK", "http://discord.test", &http.Client{Transport: rt})

	gm, err := c.GetGuildMember(context.Background(), "G1", "U1")
	if err != nil || len(gm.Roles) != 2 {
		t.Fatalf("gm=%+v err=%v", gm, err)
	}
	if err := c.AddMemberRole(context.Background(), "G1", "U1", "R1"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveMemberRole(context.Background(), "G1", "U1", "R2"); err != nil {
		t.Fatal(err)
	}
	if methods[0] != "GET" || methods[1] != "PUT" || methods[2] != "DELETE" {
		t.Fatalf("methods=%v", methods)
	}
	if paths[1] != "/guilds/G1/members/U1/roles/R1" || paths[2] != "/guilds/G1/members/U1/roles/R2" {
		t.Fatalf("paths=%v", paths)
	}
}

func TestClientRateLimitRetry(t *testing.T) {
	calls := 0
	var slept []time.Duration
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{
				StatusCode: 429,
				Body:       io.NopCloser(strings.NewReader(`{"retry_after":0.25}`)),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		}
		return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
	})
	c := NewClient("TOK", "http://discord.test", &http.Client{Transport: rt})
	c.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}
	if err := c.AddMemberRole(context.Background(), "G1", "U1", "R1"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(slept) != 1 || slept[0] != 250*time.Millisecond {
		t.Fatalf("calls=%d slept=%v", calls, slept)
	}
}

func TestClientNotFound(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{"message":"Unknown Member"}`)), Header: make(http.Header), Request: r}, nil
	})
	c := NewClient("TOK", "http://discord.test", &http.Client{Transport: rt})
	_, err := c.GetGuildMember(context.Background(), "G1", "U1")
	if !IsNotFound(err) {
		t.Fatalf("want 404, got %v", err)
	}
}
