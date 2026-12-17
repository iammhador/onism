// Package sites is ONISM's built-in list of well-known websites: each with
// the page to sign in on, every domain that uses the same account, and the
// Android apps that sign in with it. It lets the login form fill a perfect
// address, lets autofill offer a Google login on gmail.com, youtube.com or in
// the Gmail app, and lets badly saved addresses ("gmail") be fixed.
//
// Matching against it stays strict: a page belongs to a site only when its
// host is one of the site's domains or a subdomain of one, so look-alikes
// (faceb00k.com, facebook.com.evil.io) never match.
package sites

import (
	"net"
	"net/url"
	"sort"
	"strings"
	"unicode"
)

// Site is one well-known website.
type Site struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	SignIn  string   `json:"signin"`            // the page to sign in on; "" for generic ones (cPanel)
	Domains []string `json:"domains,omitempty"` // every domain using the same account
	Apps    []string `json:"apps,omitempty"`    // Android packages that sign in with it
	Aliases []string `json:"aliases,omitempty"` // other names people use ("gmail", "twitter")
	Group   string   `json:"group"`             // popular, social, dev, work, money, bd, other
}

// Group "popular" comes first in the suggestions.
var list = []Site{
	// ---- popular ----
	{Key: "google", Name: "Google", SignIn: "https://accounts.google.com/", Domains: []string{"google.com", "gmail.com", "youtube.com", "google.com.bd"}, /* not googleusercontent.com or withgoogle.com: anyone can host pages there */
		Apps:    []string{"com.google.android.gm", "com.google.android.youtube", "com.google.android.apps.bard", "com.google.android.apps.docs", "com.google.android.apps.photos"},
		Aliases: []string{"gmail", "google mail", "youtube", "gemini", "google account", "firebase", "google cloud", "gcp", "play console", "google play console"}, Group: "popular"},
	{Key: "facebook", Name: "Facebook", SignIn: "https://www.facebook.com/login/", Domains: []string{"facebook.com", "fb.com", "messenger.com"}, Apps: []string{"com.facebook.katana", "com.facebook.lite", "com.facebook.orca", "com.facebook.mlite"}, Aliases: []string{"fb", "messenger", "meta"}, Group: "popular"},
	{Key: "github", Name: "GitHub", SignIn: "https://github.com/login", Domains: []string{"github.com"}, Apps: []string{"com.github.android"}, Aliases: []string{"git hub", "gh"}, Group: "popular"},
	{Key: "instagram", Name: "Instagram", SignIn: "https://www.instagram.com/accounts/login/", Domains: []string{"instagram.com", "threads.net", "threads.com"}, Apps: []string{"com.instagram.android", "com.instagram.barcelona"}, Aliases: []string{"insta", "ig", "threads"}, Group: "popular"},
	{Key: "tiktok", Name: "TikTok", SignIn: "https://www.tiktok.com/login", Domains: []string{"tiktok.com"}, Apps: []string{"com.zhiliaoapp.musically", "com.ss.android.ugc.trill"}, Aliases: []string{"tik tok"}, Group: "popular"},
	{Key: "reddit", Name: "Reddit", SignIn: "https://www.reddit.com/login/", Domains: []string{"reddit.com"}, Apps: []string{"com.reddit.frontpage"}, Group: "popular"},
	{Key: "linkedin", Name: "LinkedIn", SignIn: "https://www.linkedin.com/login", Domains: []string{"linkedin.com"}, Apps: []string{"com.linkedin.android"}, Group: "popular"},
	{Key: "claude", Name: "Claude", SignIn: "https://claude.ai/login", Domains: []string{"claude.ai", "claude.com", "anthropic.com"}, Apps: []string{"com.anthropic.claude"}, Aliases: []string{"anthropic", "claude ai"}, Group: "popular"},
	{Key: "substack", Name: "Substack", SignIn: "https://substack.com/sign-in", Domains: []string{"substack.com"}, Apps: []string{"com.substack.app"}, Group: "popular"},
	{Key: "x", Name: "X (Twitter)", SignIn: "https://x.com/i/flow/login", Domains: []string{"x.com", "twitter.com"}, Apps: []string{"com.twitter.android"}, Aliases: []string{"x", "twitter"}, Group: "popular"},

	// ---- social ----
	{Key: "pinterest", Name: "Pinterest", SignIn: "https://www.pinterest.com/login/", Domains: []string{"pinterest.com"}, Apps: []string{"com.pinterest"}, Group: "social"},
	{Key: "snapchat", Name: "Snapchat", SignIn: "https://accounts.snapchat.com/accounts/v2/login", Domains: []string{"snapchat.com"}, Apps: []string{"com.snapchat.android"}, Group: "social"},
	{Key: "quora", Name: "Quora", SignIn: "https://www.quora.com/", Domains: []string{"quora.com"}, Apps: []string{"com.quora.android"}, Group: "social"},
	{Key: "medium", Name: "Medium", SignIn: "https://medium.com/m/signin", Domains: []string{"medium.com"}, Apps: []string{"com.medium.reader"}, Group: "social"},
	{Key: "bluesky", Name: "Bluesky", SignIn: "https://bsky.app/", Domains: []string{"bsky.app", "bsky.social"}, Apps: []string{"xyz.blueskyweb.app"}, Group: "social"},
	{Key: "mastodon", Name: "Mastodon", SignIn: "https://mastodon.social/auth/sign_in", Domains: []string{"mastodon.social"}, Apps: []string{"org.joinmastodon.android"}, Group: "social"},
	{Key: "discord", Name: "Discord", SignIn: "https://discord.com/login", Domains: []string{"discord.com", "discordapp.com"}, Apps: []string{"com.discord"}, Group: "social"},
	{Key: "telegram", Name: "Telegram", SignIn: "https://web.telegram.org/", Domains: []string{"telegram.org"}, Apps: []string{"org.telegram.messenger"}, Group: "social"},
	{Key: "whatsapp", Name: "WhatsApp", SignIn: "https://web.whatsapp.com/", Domains: []string{"whatsapp.com"}, Group: "social"},
	{Key: "behance", Name: "Behance", SignIn: "https://www.behance.net/", Domains: []string{"behance.net"}, Apps: []string{"com.behance.behance"}, Group: "social"},
	{Key: "dribbble", Name: "Dribbble", SignIn: "https://dribbble.com/session/new", Domains: []string{"dribbble.com"}, Group: "social"},
	{Key: "producthunt", Name: "Product Hunt", SignIn: "https://www.producthunt.com/", Domains: []string{"producthunt.com"}, Group: "social"},

	// ---- developer ----
	{Key: "gitlab", Name: "GitLab", SignIn: "https://gitlab.com/users/sign_in", Domains: []string{"gitlab.com"}, Group: "dev"},
	{Key: "namecheap", Name: "Namecheap", SignIn: "https://www.namecheap.com/myaccount/login/", Domains: []string{"namecheap.com"}, Group: "dev"},
	{Key: "atlassian", Name: "Atlassian (Jira, Trello, Bitbucket)", SignIn: "https://id.atlassian.com/login", Domains: []string{"atlassian.com", "atlassian.net", "trello.com", "bitbucket.org"},
		Apps: []string{"com.trello", "com.atlassian.android.jira.core"}, Aliases: []string{"atlassian", "jira", "trello", "bitbucket", "confluence"}, Group: "dev"},
	{Key: "npm", Name: "npm", SignIn: "https://www.npmjs.com/login", Domains: []string{"npmjs.com"}, Aliases: []string{"npmjs"}, Group: "dev"},
	{Key: "pypi", Name: "PyPI", SignIn: "https://pypi.org/account/login/", Domains: []string{"pypi.org"}, Group: "dev"},
	{Key: "docker", Name: "Docker Hub", SignIn: "https://login.docker.com/", Domains: []string{"docker.com"}, Aliases: []string{"docker"}, Group: "dev"},
	{Key: "stackoverflow", Name: "Stack Overflow", SignIn: "https://stackoverflow.com/users/login", Domains: []string{"stackoverflow.com", "stackexchange.com"}, Aliases: []string{"stack overflow", "stackexchange"}, Group: "dev"},
	{Key: "vercel", Name: "Vercel", SignIn: "https://vercel.com/login", Domains: []string{"vercel.com"}, Group: "dev"},
	{Key: "netlify", Name: "Netlify", SignIn: "https://app.netlify.com/login", Domains: []string{"netlify.com"}, Group: "dev"},
	{Key: "cloudflare", Name: "Cloudflare", SignIn: "https://dash.cloudflare.com/login", Domains: []string{"cloudflare.com"}, Group: "dev"},
	{Key: "supabase", Name: "Supabase", SignIn: "https://supabase.com/dashboard/sign-in", Domains: []string{"supabase.com"}, Group: "dev"},
	{Key: "aws", Name: "AWS", SignIn: "https://signin.aws.amazon.com/", Domains: []string{"aws.amazon.com", "signin.aws.amazon.com", "console.aws.amazon.com"}, Aliases: []string{"amazon web services", "aws console"}, Group: "dev"},
	{Key: "microsoft", Name: "Microsoft (Outlook, Azure)", SignIn: "https://login.live.com/", Domains: []string{"live.com", "outlook.com", "microsoft.com", "microsoftonline.com", "office.com", "azure.com", "hotmail.com", "xbox.com"},
		Apps: []string{"com.microsoft.office.outlook", "com.microsoft.teams", "com.microsoft.skydrive"}, Aliases: []string{"microsoft", "outlook", "hotmail", "azure", "office 365", "microsoft 365", "teams"}, Group: "dev"},
	{Key: "digitalocean", Name: "DigitalOcean", SignIn: "https://cloud.digitalocean.com/login", Domains: []string{"digitalocean.com"}, Aliases: []string{"digital ocean"}, Group: "dev"},
	{Key: "hetzner", Name: "Hetzner", SignIn: "https://accounts.hetzner.com/login", Domains: []string{"hetzner.com", "hetzner.cloud"}, Group: "dev"},
	{Key: "linode", Name: "Linode (Akamai)", SignIn: "https://login.linode.com/login", Domains: []string{"linode.com"}, Aliases: []string{"linode"}, Group: "dev"},
	{Key: "render", Name: "Render", SignIn: "https://dashboard.render.com/login", Domains: []string{"render.com"}, Group: "dev"},
	{Key: "railway", Name: "Railway", SignIn: "https://railway.com/login", Domains: []string{"railway.com", "railway.app"}, Group: "dev"},
	{Key: "heroku", Name: "Heroku", SignIn: "https://id.heroku.com/login", Domains: []string{"heroku.com"}, Group: "dev"},
	{Key: "cloud", Name: "Cloud", SignIn: "https://auth.cloud.com/login", Domains: []string{"cloud.com", "cloud.in"}, Group: "dev"},
	{Key: "godaddy", Name: "GoDaddy", SignIn: "https://sso.godaddy.com/", Domains: []string{"godaddy.com"}, Aliases: []string{"go daddy"}, Group: "dev"},
	{Key: "porkbun", Name: "Porkbun", SignIn: "https://porkbun.com/account/login", Domains: []string{"porkbun.com"}, Group: "dev"},
	{Key: "postman", Name: "Postman", SignIn: "https://identity.getpostman.com/login", Domains: []string{"postman.com", "getpostman.com"}, Group: "dev"},
	{Key: "sentry", Name: "Sentry", SignIn: "https://sentry.io/auth/login/", Domains: []string{"sentry.io"}, Group: "dev"},
	{Key: "notion", Name: "Notion", SignIn: "https://www.notion.so/login", Domains: []string{"notion.so", "notion.com"}, Apps: []string{"notion.id"}, Group: "dev"},
	{Key: "slack", Name: "Slack", SignIn: "https://slack.com/signin", Domains: []string{"slack.com"}, Apps: []string{"com.Slack"}, Group: "dev"},
	{Key: "figma", Name: "Figma", SignIn: "https://www.figma.com/login", Domains: []string{"figma.com"}, Apps: []string{"com.figma.mirror"}, Group: "dev"},
	{Key: "canva", Name: "Canva", SignIn: "https://www.canva.com/login", Domains: []string{"canva.com"}, Apps: []string{"com.canva.editor"}, Group: "dev"},
	{Key: "openai", Name: "ChatGPT (OpenAI)", SignIn: "https://chatgpt.com/auth/login", Domains: []string{"chatgpt.com", "openai.com"}, Apps: []string{"com.openai.chatgpt"}, Aliases: []string{"chatgpt", "openai", "chat gpt"}, Group: "dev"},
	{Key: "perplexity", Name: "Perplexity", SignIn: "https://www.perplexity.ai/", Domains: []string{"perplexity.ai"}, Apps: []string{"ai.perplexity.app.android"}, Group: "dev"},
	{Key: "huggingface", Name: "Hugging Face", SignIn: "https://huggingface.co/login", Domains: []string{"huggingface.co"}, Aliases: []string{"huggingface", "hf"}, Group: "dev"},
	{Key: "kaggle", Name: "Kaggle", SignIn: "https://www.kaggle.com/account/login", Domains: []string{"kaggle.com"}, Group: "dev"},
	{Key: "leetcode", Name: "LeetCode", SignIn: "https://leetcode.com/accounts/login/", Domains: []string{"leetcode.com"}, Group: "dev"},
	{Key: "codepen", Name: "CodePen", SignIn: "https://codepen.io/login", Domains: []string{"codepen.io"}, Group: "dev"},
	{Key: "replit", Name: "Replit", SignIn: "https://replit.com/login", Domains: []string{"replit.com"}, Group: "dev"},
	{Key: "devto", Name: "DEV Community", SignIn: "https://dev.to/enter", Domains: []string{"dev.to"}, Aliases: []string{"dev.to", "devto", "dev community"}, Group: "dev"},
	{Key: "hashnode", Name: "Hashnode", SignIn: "https://hashnode.com/onboard", Domains: []string{"hashnode.com"}, Group: "dev"},
	{Key: "expo", Name: "Expo", SignIn: "https://expo.dev/login", Domains: []string{"expo.dev"}, Group: "dev"},
	{Key: "apple", Name: "Apple ID (Developer)", SignIn: "https://account.apple.com/", Domains: []string{"apple.com", "icloud.com"}, Aliases: []string{"apple", "apple id", "icloud", "apple developer"}, Group: "dev"},
	{Key: "stripe", Name: "Stripe", SignIn: "https://dashboard.stripe.com/login", Domains: []string{"stripe.com"}, Apps: []string{"com.stripe.android.dashboard"}, Group: "dev"},
	{Key: "sendgrid", Name: "SendGrid", SignIn: "https://login.sendgrid.com/", Domains: []string{"sendgrid.com"}, Group: "dev"},
	{Key: "mailgun", Name: "Mailgun", SignIn: "https://login.mailgun.com/login/", Domains: []string{"mailgun.com"}, Group: "dev"},
	{Key: "twilio", Name: "Twilio", SignIn: "https://www.twilio.com/login", Domains: []string{"twilio.com"}, Group: "dev"},
	{Key: "proton", Name: "Proton Mail", SignIn: "https://account.proton.me/login", Domains: []string{"proton.me", "protonmail.com"}, Apps: []string{"ch.protonmail.android"}, Aliases: []string{"proton", "protonmail"}, Group: "dev"},
	{Key: "cpanel", Name: "cPanel", Aliases: []string{"cpanel", "whm"}, Group: "dev"},
	{Key: "wordpress", Name: "WordPress admin", Aliases: []string{"wordpress", "wp admin", "wp-admin"}, Group: "dev"},
	{Key: "wordpresscom", Name: "WordPress.com", SignIn: "https://wordpress.com/log-in", Domains: []string{"wordpress.com"}, Group: "dev"},
	{Key: "shopify", Name: "Shopify", SignIn: "https://accounts.shopify.com/lookup", Domains: []string{"shopify.com"} /* not myshopify.com: every store is one */, Apps: []string{"com.shopify.mobile"}, Group: "dev"},

	// ---- work ----
	{Key: "upwork", Name: "Upwork", SignIn: "https://www.upwork.com/ab/account-security/login", Domains: []string{"upwork.com"}, Group: "work"},
	{Key: "zoho", Name: "Zoho Mail", SignIn: "https://www.zoho.com/mail/login.html", Domains: []string{"zoho.com", "zoho.in", "zoho.eu", "zohomail.com"}, Apps: []string{"com.zoho.mail"}, Aliases: []string{"zoho", "zohomail"}, Group: "work"},
	{Key: "fiverr", Name: "Fiverr", SignIn: "https://www.fiverr.com/login", Domains: []string{"fiverr.com"}, Apps: []string{"com.fiverr.fiverr"}, Group: "work"},
	{Key: "zoom", Name: "Zoom", SignIn: "https://zoom.us/signin", Domains: []string{"zoom.us", "zoom.com"}, Apps: []string{"us.zoom.videomeetings"}, Group: "work"},
	{Key: "dropbox", Name: "Dropbox", SignIn: "https://www.dropbox.com/login", Domains: []string{"dropbox.com"}, Apps: []string{"com.dropbox.android"}, Group: "work"},
	{Key: "asana", Name: "Asana", SignIn: "https://app.asana.com/-/login", Domains: []string{"asana.com"}, Group: "work"},
	{Key: "envato", Name: "Envato", SignIn: "https://account.envato.com/sign_in", Domains: []string{"envato.com", "themeforest.net", "codecanyon.net"}, Aliases: []string{"themeforest", "codecanyon"}, Group: "work"},
	{Key: "freepik", Name: "Freepik", SignIn: "https://www.freepik.com/log-in", Domains: []string{"freepik.com"}, Group: "work"},
	{Key: "adobe", Name: "Adobe", SignIn: "https://account.adobe.com/", Domains: []string{"adobe.com"}, Group: "work"},
	{Key: "mailchimp", Name: "Mailchimp", SignIn: "https://login.mailchimp.com/", Domains: []string{"mailchimp.com"}, Group: "work"},
	{Key: "yahoo", Name: "Yahoo Mail", SignIn: "https://login.yahoo.com/", Domains: []string{"yahoo.com"}, Apps: []string{"com.yahoo.mobile.client.android.mail"}, Aliases: []string{"yahoo"}, Group: "work"},
	{Key: "udemy", Name: "Udemy", SignIn: "https://www.udemy.com/join/login-popup/", Domains: []string{"udemy.com"}, Apps: []string{"com.udemy.android"}, Group: "work"},
	{Key: "coursera", Name: "Coursera", SignIn: "https://www.coursera.org/?authMode=login", Domains: []string{"coursera.org"}, Apps: []string{"org.coursera.android"}, Group: "work"},

	// ---- money ----
	{Key: "paypal", Name: "PayPal", SignIn: "https://www.paypal.com/signin", Domains: []string{"paypal.com"}, Apps: []string{"com.paypal.android.p2pmobile"}, Group: "money"},
	{Key: "payoneer", Name: "Payoneer", SignIn: "https://login.payoneer.com/", Domains: []string{"payoneer.com"}, Apps: []string{"com.payoneer.android"}, Group: "money"},
	{Key: "wise", Name: "Wise", SignIn: "https://wise.com/login", Domains: []string{"wise.com", "transferwise.com"}, Apps: []string{"com.transferwise.android"}, Aliases: []string{"transferwise"}, Group: "money"},
	{Key: "binance", Name: "Binance", SignIn: "https://accounts.binance.com/en/login", Domains: []string{"binance.com"}, Apps: []string{"com.binance.dev"}, Group: "money"},
	{Key: "amazon", Name: "Amazon", SignIn: "https://www.amazon.com/ap/signin", Domains: []string{"amazon.com", "amazon.co.uk", "amazon.in", "amazon.de"}, Apps: []string{"com.amazon.mShop.android.shopping"}, Group: "money"},
	{Key: "netflix", Name: "Netflix", SignIn: "https://www.netflix.com/login", Domains: []string{"netflix.com"}, Apps: []string{"com.netflix.mediaclient"}, Group: "money"},
	{Key: "spotify", Name: "Spotify", SignIn: "https://accounts.spotify.com/login", Domains: []string{"spotify.com"}, Apps: []string{"com.spotify.music"}, Group: "money"},
	{Key: "airbnb", Name: "Airbnb", SignIn: "https://www.airbnb.com/login", Domains: []string{"airbnb.com"}, Apps: []string{"com.airbnb.android"}, Group: "money"},
	{Key: "booking", Name: "Booking.com", SignIn: "https://account.booking.com/sign-in", Domains: []string{"booking.com"}, Apps: []string{"com.booking"}, Aliases: []string{"booking"}, Group: "money"},
	{Key: "uber", Name: "Uber", SignIn: "https://auth.uber.com/", Domains: []string{"uber.com"}, Apps: []string{"com.ubercab"}, Group: "money"},

	// ---- Bangladesh ----
	{Key: "bkash", Name: "bKash", SignIn: "https://www.bkash.com/", Domains: []string{"bkash.com"}, Apps: []string{"com.bKash.customerapp"}, Group: "bd"},
	{Key: "bulksmsbd", Name: "BulkSMS BD", SignIn: "https://bulksmsbd.com/", Domains: []string{"bulksmsbd.com"}, Aliases: []string{"bulk sms bd", "bulksms"}, Group: "bd"},
	{Key: "nagad", Name: "Nagad", SignIn: "https://nagad.com.bd/", Domains: []string{"nagad.com.bd"}, Apps: []string{"com.konasl.nagad"}, Group: "bd"},
	{Key: "daraz", Name: "Daraz", SignIn: "https://member.daraz.com.bd/user/login", Domains: []string{"daraz.com.bd"}, Apps: []string{"com.daraz.android"}, Group: "bd"},
	{Key: "pathao", Name: "Pathao", SignIn: "https://pathao.com/", Domains: []string{"pathao.com"}, Apps: []string{"com.pathao.user"}, Group: "bd"},
	{Key: "foodpanda", Name: "foodpanda", SignIn: "https://www.foodpanda.com.bd/login/new", Domains: []string{"foodpanda.com.bd"}, Apps: []string{"com.global.foodpanda.android"}, Group: "bd"},
	{Key: "mygp", Name: "MyGP (Grameenphone)", SignIn: "https://www.grameenphone.com/", Domains: []string{"grameenphone.com"}, Apps: []string{"com.portonics.mygp"}, Aliases: []string{"mygp", "grameenphone", "gp"}, Group: "bd"},
	{Key: "robi", Name: "Robi", SignIn: "https://www.robi.com.bd/", Domains: []string{"robi.com.bd"}, Group: "bd"},
	{Key: "banglalink", Name: "Banglalink", SignIn: "https://www.banglalink.net/", Domains: []string{"banglalink.net"}, Group: "bd"},
	{Key: "chaldal", Name: "Chaldal", SignIn: "https://chaldal.com/", Domains: []string{"chaldal.com"}, Group: "bd"},
	{Key: "bikroy", Name: "Bikroy", SignIn: "https://bikroy.com/en/login", Domains: []string{"bikroy.com"}, Group: "bd"},
	{Key: "bdjobs", Name: "Bdjobs", SignIn: "https://www.bdjobs.com/", Domains: []string{"bdjobs.com"}, Group: "bd"},
	{Key: "bracbank", Name: "BRAC Bank (Astha)", SignIn: "https://www.bracbank.com/", Domains: []string{"bracbank.com"}, Aliases: []string{"brac bank", "astha"}, Group: "bd"},
	{Key: "citybank", Name: "City Bank (Citytouch)", SignIn: "https://www.citytouch.com.bd/", Domains: []string{"thecitybank.com", "citytouch.com.bd"}, Aliases: []string{"city bank", "citytouch"}, Group: "bd"},
	{Key: "dbbl", Name: "Dutch-Bangla Bank (Rocket)", SignIn: "https://www.dutchbanglabank.com/", Domains: []string{"dutchbanglabank.com"}, Aliases: []string{"dbbl", "rocket", "dutch bangla"}, Group: "bd"},
}

// All is the whole list, the person's own sites first.
func All() []Site { return list }

// Byte-for-byte lookup tables, built once.
var (
	byDomain = map[string]*Site{}
	byName   = map[string]*Site{}
	byApp    = map[string]*Site{}
)

func init() {
	for i := range list {
		s := &list[i]
		for _, d := range s.Domains {
			byDomain[d] = s
		}
		for _, n := range append([]string{s.Name, s.Key}, s.Aliases...) {
			if k := nameKey(n); k != "" {
				if _, taken := byName[k]; !taken {
					byName[k] = s
				}
			}
		}
		for _, p := range s.Apps {
			byApp[p] = s
		}
	}
}

// nameKey folds a name for comparing: lowercase letters and digits only.
func nameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Host normalises a host: lowercase, no port, no trailing dot, no "www.".
func Host(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	return strings.TrimPrefix(h, "www.")
}

// ForDomain is the site a page's host belongs to: one of its domains or a
// subdomain of one (the longest domain wins). nil when unknown.
// Shared parents: domains whose subdomains belong to different people (a
// blog, a store, a tenant, a hosted app). A page on one of them is never
// taken for the parent's own site, or for a login saved on another one.
var shared = []string{
	"wordpress.com", "atlassian.net", "blogspot.com", "myshopify.com", "herokuapp.com", "vercel.app", "netlify.app",
	"pages.dev", "workers.dev", "web.app", "firebaseapp.com", "appspot.com", "azurewebsites.net", "cloudfront.net",
	"amazonaws.com", "googleusercontent.com", "withgoogle.com", "github.io", "gitlab.io", "glitch.me", "repl.co",
	"wixsite.com", "squarespace.com", "weebly.com", "notion.site", "substack.com", "medium.com", "tumblr.com",
	"zendesk.com", "freshdesk.com", "slack.com", "sharepoint.com", "my.salesforce.com", "force.com",
}

// UnderShared: host is a subdomain of a shared parent (not the parent itself,
// and not its usual www).
func UnderShared(host string) bool {
	h := Host(host)
	for _, p := range shared {
		if strings.HasSuffix(h, "."+p) && h != "www."+p {
			return true
		}
	}
	return false
}

func ForDomain(host string) *Site {
	h := Host(host)
	if UnderShared(h) {
		return nil
	}
	for h != "" {
		if s, ok := byDomain[h]; ok {
			return s
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return nil
		}
		h = h[i+1:]
		if !strings.Contains(h, ".") && byDomain[h] == nil { // never match a bare TLD
			return nil
		}
	}
	return nil
}

// ForApp is the site an Android package signs in with. nil when unknown.
func ForApp(pkg string) *Site { return byApp[strings.TrimSpace(pkg)] }

// ByName finds a site by its name, key or an alias ("Gmail", "twitter",
// "Zoho Mail"). It also accepts a name followed by a note, as titles often
// are: "Gmail · work", "Facebook (personal)", "GitHub - agency".
func ByName(name string) *Site {
	if s := byName[nameKey(name)]; s != nil {
		return s
	}
	first := strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("·|()[]:/,–—-", r) })
	if len(first) > 1 {
		if s := byName[nameKey(first[0])]; s != nil {
			return s
		}
	}
	return nil
}

// Exact finds a site only when the whole name is its name, key or an alias
// (no "Gmail · work" notes): for changes made without asking.
func Exact(name string) *Site { return byName[nameKey(name)] }

// Resolve reads a saved address or name: a URL or host ("gmail.com",
// "https://accounts.google.com/x") by its domain, else a bare word
// ("gmail") by name.
func Resolve(v string) *Site {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if h := hostOf(v); h != "" && strings.Contains(h, ".") {
		return ForDomain(h)
	}
	return ByName(v)
}

func hostOf(v string) string {
	if strings.ContainsAny(v, " \t") {
		return ""
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return ""
	}
	return Host(u.Host)
}

// Search lists sites whose name, alias or domain contains q (all when q is
// empty), the person's own first, then by how early q matches.
func Search(q string) []Site {
	k := nameKey(q)
	type hit struct {
		s     Site
		score int
	}
	var hits []hit
	for i, s := range list {
		score := -1
		if k == "" {
			score = 0
		} else {
			for _, n := range append(append([]string{s.Name, s.Key}, s.Aliases...), s.Domains...) {
				nk := nameKey(n)
				switch {
				case nk == k:
					score = max(score, 3)
				case strings.HasPrefix(nk, k):
					score = max(score, 2)
				case strings.Contains(nk, k):
					score = max(score, 1)
				}
			}
		}
		if score < 0 {
			continue
		}
		if s.Group == "popular" {
			score += 10
		}
		hits = append(hits, hit{list[i], score})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]Site, len(hits))
	for i, h := range hits {
		out[i] = h.s
	}
	return out
}
