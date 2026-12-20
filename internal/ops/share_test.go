package ops

import (
	"github.com/daviddwlee84/lazyminecraft/internal/config"
	"testing"
)

func TestShareAddress(t *testing.T) {
	c := config.Config{Servers: map[string]config.Server{}, Hosts: map[string]config.Host{"remote": {SSH: "secret-alias"}}}
	o := New(c)
	for _, tc := range []struct {
		host, addr, expected string
		port                 int
	}{{"remote", "", "", 0}, {"remote", "invalid\n.example", "", 0}, {"remote", "play.example.org", "play.example.org:25565", 0}, {"local", "", "127.0.0.1:30000", 30000}, {"remote", "user@example.com", "", 0}} {
		c.Servers["test"] = config.Server{Host: tc.host, Edition: "java", Port: tc.port, ShareAddress: tc.addr}
		i, e := o.Invite(t.Context(), "test")
		if (tc.expected == "") != (e != nil) || e == nil && i.Endpoint() != tc.expected {
			t.Fatalf("%+v: %+v %v", tc, i, e)
		}
	}
}
