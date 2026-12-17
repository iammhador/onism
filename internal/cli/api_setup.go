package cli

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"vault/internal/config"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/store"
	"vault/internal/vcrypto"
	"vault/internal/words"
)

// appMode: running inside the Android app (it sets VAULT_APP=1). The app does
// clipboard and notifications natively, so the server hands copied values to
// the page instead of using a clipboard tool, and never notifies itself.
func appMode() bool { return os.Getenv("VAULT_APP") == "1" }

type r2Req struct {
	Account    string `json:"account"` // account id or endpoint URL
	Bucket     string `json:"bucket"`
	AccessKey  string `json:"access_key"`
	SecretKey  string `json:"secret_key"`
	Passphrase string `json:"passphrase"`
}

func (b *r2Req) creds() (remote.Creds, error) {
	c := remote.Creds{
		Endpoint:  remote.EndpointFromAccount(b.Account),
		Bucket:    remote.BucketName(b.Bucket),
		AccessKey: strings.TrimSpace(b.AccessKey),
		SecretKey: strings.TrimSpace(b.SecretKey),
		Region:    "auto",
	}
	if strings.TrimSpace(b.Account) == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return c, badReq("all four are needed: Account ID, bucket name, Access Key ID and Secret Access Key")
	}
	return c, nil
}

func (a *App) initialized() bool {
	_, err := store.Open(a.Home)
	return err == nil && len(keys.Groups(a.Home)) > 0
}

// apiSetup handles first-run setup, sync setup and settings. ok is false for
// paths it does not own.
func (a *App) apiSetup(r *http.Request, path string, post bool) (res any, status int, err error, ok bool) {
	if !post {
		return nil, 0, nil, false
	}
	switch path {
	case "setup/words": // a passphrase to write down
		return map[string]any{"passphrase": words.Passphrase(6)}, 200, nil, true

	case "setup/test": // are these R2 details right? Nothing is saved.
		var b r2Req
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		c, err := b.creds()
		if err != nil {
			return nil, 0, err, true
		}
		var gmk []byte
		if a.initialized() {
			gmk = a.peekGMK(a.defaultGroup())
		}
		vault, err := a.checkConnect(&c, gmk)
		if err != nil {
			return nil, 0, badReq(err.Error()), true
		}
		return map[string]any{"ok": true, "vault": vault}, 200, nil, true

	case "setup/init":
		var b struct {
			Passphrase string `json:"passphrase"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		if a.initialized() {
			return nil, 0, &apiErr{409, "bad_request", "this device already has a vault", nil}, true
		}
		pass := []byte(b.Passphrase)
		defer vcrypto.Wipe(pass)
		if len([]rune(b.Passphrase)) < 12 {
			return nil, 0, badReq("use at least 12 characters (6 random words is best)"), true
		}
		st, err := store.Init(a.Home)
		if err != nil {
			return nil, 0, err, true
		}
		a.st = st
		if _, err := a.createVault(pass, defaultWorkspaces); err != nil {
			return nil, 0, err, true
		}
		_, _, _ = config.WriteDefault()
		return a.apiState(), 200, nil, true

	case "setup/join":
		var b r2Req
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		if a.initialized() {
			return nil, 0, &apiErr{409, "bad_request", "this device already has a vault", nil}, true
		}
		c, err := b.creds()
		if err != nil {
			return nil, 0, err, true
		}
		st, err := store.Init(a.Home)
		if err != nil {
			return nil, 0, err, true
		}
		a.st = st
		pass := []byte(b.Passphrase)
		defer vcrypto.Wipe(pass)
		n, err := a.joinWith(c, pass)
		if errors.Is(err, keys.ErrWrongPassphrase) {
			return nil, 0, &apiErr{403, "wrong_passphrase", "wrong passphrase", nil}, true
		}
		if err != nil {
			return nil, 0, err, true
		}
		_, _, _ = config.WriteDefault()
		out := a.apiState()
		out["items"] = n
		return out, 200, nil, true

	case "remote":
		var b r2Req
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		gmk, err := a.gmk(a.defaultGroup(), false)
		if err != nil {
			return nil, 0, err, true
		}
		c, err := b.creds()
		if err != nil {
			return nil, 0, err, true
		}
		if _, err := a.checkConnect(&c, gmk); err != nil {
			return nil, 0, badReq(err.Error()), true
		}
		if err := a.saveCreds(gmk, c); err != nil {
			return nil, 0, err, true
		}
		res, err := a.doSync(remote.Both, false, 5*time.Minute)
		e := ""
		if err != nil {
			e = err.Error()
		}
		return map[string]any{"pushed": res.Pushed, "pulled": res.Pulled, "error": e, "state": a.apiState()}, 200, nil, true

	case "settings":
		var b struct {
			Default *string `json:"default"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		if b.Default != nil {
			t := strings.TrimPrefix(strings.TrimSpace(*b.Default), "@")
			wss, locked, err := a.workspaces(false)
			if err != nil {
				return nil, 0, err, true
			}
			if _, _, err := a.target(t, wss, locked); err != nil {
				return nil, 0, badReq("no such place: @" + t), true
			}
			if err := config.SetDefault(t); err != nil {
				return nil, 0, err, true
			}
			if cfg, err := config.Load(); err == nil {
				a.Cfg = cfg
			}
		}
		return a.apiState(), 200, nil, true
	}
	return nil, 0, nil, false
}
