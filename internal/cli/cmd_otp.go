package cli

import (
	"fmt"
	"net/http"
	"strings"

	"vault/internal/store"
	"vault/internal/totp"
)

// 2FA codes. A login keeps its authenticator key in a secret "totp" (or
// "otp") field; vault turns it into the current 6-digit code. The key itself
// never leaves the engine: the page and the menus only ever get codes.

// totpKey returns the item's parsed 2FA key, if it has one.
func totpKey(v *store.View) (*totp.Key, bool, error) {
	for _, f := range v.Fields {
		if totp.IsField(f.K) && strings.TrimSpace(f.V) != "" {
			k, err := totp.Parse(f.V)
			return k, true, err
		}
	}
	return nil, false, nil
}

// itemCode is the current code for v, with the seconds it stays valid.
func (a *App) itemCode(v *store.View) (code string, remaining, period int, err error) {
	k, ok, err := totpKey(v)
	if !ok {
		return "", 0, 0, fail(exitUsage, "%s has no 2FA key (add one as the secret field totp)", v.Title)
	}
	if err != nil {
		return "", 0, 0, fail(exitErr, "%s: the saved 2FA key can't be read: %v", v.Title, err)
	}
	code, remaining = k.CodeAt(a.now())
	return code, remaining, k.Period, nil
}

// cmdOTP copies (or prints) a login's current 2FA code.
func (a *App) cmdOTP(args []string) error {
	fs, err := parseFlags(args, []string{"print", "json"}, nil, map[string]string{"-p": "print"})
	if err != nil {
		return err
	}
	if len(fs.rest) == 0 {
		return fail(exitUsage, "usage: onism otp <ref> [--print]")
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	var withKey []*store.View
	for _, v := range live(vs) {
		if _, ok, _ := totpKey(v); ok {
			withKey = append(withKey, v)
		}
	}
	v, err := a.resolve(withKey, strings.Join(fs.rest, " "))
	if err != nil {
		return err
	}
	code, remaining, period, err := a.itemCode(v)
	if err != nil {
		return err
	}
	switch {
	case fs.b["json"]:
		return a.writeJSON(map[string]any{"code": code, "remaining": remaining, "period": period, "title": v.Title})
	case fs.b["print"]:
		fmt.Fprintln(a.out, code)
		return nil
	}
	if err := a.copyValue(code, true); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "copied 2FA code · %s · valid %ds more\n", v.Title, remaining)
	return nil
}

// checkSecretValue refuses a 2FA key that can't make codes, so a typo is
// caught when it is saved instead of at the next login.
func checkSecretValue(k, v string) error {
	if totp.IsField(k) {
		if _, err := totp.Parse(v); err != nil {
			return badReq(err.Error())
		}
	}
	return nil
}

// apiOTP: POST /api/totp {"id"} → the current code (never the key).
func (a *App) apiOTP(r *http.Request, path string, post bool) (any, int, error, bool) {
	if path != "totp" || !post {
		return nil, 0, nil, false
	}
	var b struct {
		ID   string `json:"id"`
		Copy bool   `json:"copy"` // laptop: the engine copies it (the app copies it itself)
	}
	if err := decode(r, &b); err != nil {
		return nil, 0, err, true
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, 0, err, true
	}
	v, err := byID(vs, b.ID)
	if err != nil {
		return nil, 0, err, true
	}
	code, remaining, period, err := a.itemCode(v)
	if err != nil {
		return nil, 0, badReq(err.Error()), true
	}
	res := map[string]any{"code": code, "remaining": remaining, "period": period, "clears_in": a.Cfg.ClipSeconds}
	if b.Copy && !appMode() {
		if err := a.copyValue(code, true); err != nil {
			return nil, 0, err, true
		}
		res["copied"] = true
	}
	return res, 200, nil, true
}
