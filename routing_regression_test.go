package main

import "testing"

// Exercises the shipped rules using destinations the app is intended to route.
// This is a local policy test; no requests leave the computer.
func TestShippedDomesticAndOverseasRoutes(t *testing.T) {
	geo, err := loadGeo(".")
	if err != nil {
		t.Fatal(err)
	}
	policy, _, err := readPolicy("rules.json", geo)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host string
		want action
	}{
		{"www.baidu.com", direct},
		{"meeting.tencent.com", direct},
		{"deepseek.com", direct},
		{"223.5.5.5", direct},
		{"127.0.0.1", direct},
		{"chatgpt.com", ur},
		{"api.openai.com", ur},
		{"gemini.google.com", ur},
		{"claude.ai", ur},
		{"muse.ai", ur},
	} {
		t.Run(tc.host, func(t *testing.T) {
			got, reason := policy.choose("auto", tc.host)
			if got != tc.want {
				t.Fatalf("route = %s (%s), want %s", got, reason, tc.want)
			}
		})
	}
}

func TestRoutingCheckAcceptsURLsAndRejectsCredentials(t *testing.T) {
	for input, want := range map[string]string{
		"https://chatgpt.com/some/path?q=1": "chatgpt.com",
		"www.baidu.com":                     "www.baidu.com",
		"223.5.5.5":                         "223.5.5.5",
	} {
		got, err := routingCheckTarget(input)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"https://name:password@example.com/", "file://example.com/", "https://"} {
		if _, err := routingCheckTarget(input); err == nil {
			t.Errorf("accepted invalid input %q", input)
		}
	}
}
