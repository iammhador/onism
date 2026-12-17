package sites

import (
	"net/url"
	"strings"
	"testing"
)

func key(s *Site) string {
	if s == nil {
		return ""
	}
	return s.Key
}

func TestForDomain(t *testing.T) {
	cases := map[string]string{
		"gmail.com": "google", "mail.google.com": "google", "accounts.google.com": "google", "www.youtube.com": "google",
		"m.facebook.com": "facebook", "messenger.com": "facebook", "WWW.FACEBOOK.COM.": "facebook",
		"x.com": "x", "twitter.com": "x", "mobile.twitter.com": "x",
		"console.aws.amazon.com": "aws", "www.amazon.com": "amazon", "ap.www.namecheap.com": "namecheap",
		"mail.zoho.com": "zoho", "bulksmsbd.com": "bulksmsbd", "claude.ai": "claude", "github.com:443": "github",
		"member.daraz.com.bd": "daraz",
		// look-alikes and unknowns never match
		"faceb00k.com": "", "facebook.com.evil.io": "", "evilfacebook.com": "", "notgithub.com": "",
		"github.io": "", "com": "", "": "", "co.uk": "", "acme.example": "",
	}
	for h, want := range cases {
		if got := key(ForDomain(h)); got != want {
			t.Errorf("ForDomain(%q) = %q, want %q", h, got, want)
		}
	}
}

func TestForAppAndByName(t *testing.T) {
	for pkg, want := range map[string]string{"com.google.android.gm": "google", "com.facebook.katana": "facebook", "com.instagram.android": "instagram",
		"com.twitter.android": "x", "com.anthropic.claude": "claude", "com.bKash.customerapp": "bkash", "com.android.chrome": "", "": ""} {
		if got := key(ForApp(pkg)); got != want {
			t.Errorf("ForApp(%q) = %q, want %q", pkg, got, want)
		}
	}
	for name, want := range map[string]string{"Gmail": "google", "gmail": "google", "Google Mail": "google", "YouTube": "google", "Twitter": "x",
		"Zoho Mail": "zoho", "zoho": "zoho", "BulkSMS BD": "bulksmsbd", "Facebook (personal)": "facebook", "Gmail · work": "google",
		"GitHub - agency": "github", "ChatGPT": "openai", "Jira": "atlassian", "cPanel": "cpanel",
		"Work mail": "", "acme production": "", "My bank": "", "": ""} {
		if got := key(ByName(name)); got != want {
			t.Errorf("ByName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	for v, want := range map[string]string{"gmail": "google", "https://accounts.google.com/x": "google", "gmail.com": "google",
		"namecheap.com/myaccount": "namecheap", "facebook": "facebook", "https://cp.acme.example:2083": "", "localhost": "", "my site": ""} {
		if got := key(Resolve(v)); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestSearchAndData(t *testing.T) {
	if s := Search("git"); len(s) < 2 || s[0].Key != "github" {
		t.Fatalf("Search(git) = %v (GitHub, one of the person's own, must come first)", s)
	}
	if len(Search("")) != len(All()) {
		t.Fatal("empty search lists everything")
	}
	seenDomain := map[string]string{}
	seenKey := map[string]bool{}
	for _, s := range All() {
		if seenKey[s.Key] || s.Key == "" || s.Name == "" {
			t.Errorf("bad or repeated key %q", s.Key)
		}
		seenKey[s.Key] = true
		if s.SignIn != "" {
			u, err := url.Parse(s.SignIn)
			if err != nil || u.Scheme != "https" || ForDomain(u.Host) != ForDomain(u.Host) || key(ForDomain(u.Host)) != s.Key {
				t.Errorf("%s: sign-in page %q must be https on one of its own domains", s.Key, s.SignIn)
			}
		}
		for _, d := range s.Domains {
			if d != strings.ToLower(d) || strings.HasPrefix(d, "www.") || !strings.Contains(d, ".") {
				t.Errorf("%s: domain %q must be lowercase, without www, with a dot", s.Key, d)
			}
			if other, dup := seenDomain[d]; dup {
				t.Errorf("domain %q is in both %s and %s", d, other, s.Key)
			}
			seenDomain[d] = s.Key
		}
	}
}
