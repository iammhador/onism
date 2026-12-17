package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"vault/internal/desktop"
	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/vcrypto"
)

// Sync credentials live in $VAULT_HOME/remote.vcred, sealed with the default
// group's key, and are never synced or put in dotfiles. After an unlock they
// are also kept in the key cache with no expiry, so timers can keep syncing
// ciphertext while the vault itself is locked, until logout or reboot.

func (a *App) credsPath() string { return filepath.Join(a.Home, "remote.vcred") }

var credsAD = []byte("vault/remote/v1")

func (a *App) remoteConfigured() bool {
	_, err := os.Stat(a.credsPath())
	return err == nil
}

type sealedCreds struct {
	V     int    `json:"v"`
	Nonce []byte `json:"nonce"`
	CT    []byte `json:"ct"`
}

func (a *App) saveCreds(gmk []byte, c remote.Creds) error {
	pt, _ := json.Marshal(c)
	defer vcrypto.Wipe(pt)
	nonce, ct, err := vcrypto.Seal(gmk, pt, credsAD)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(sealedCreds{V: 1, Nonce: nonce, CT: ct})
	if err := fsutil.WriteAtomic(a.credsPath(), b, 0o600); err != nil {
		return err
	}
	_ = a.cache.PutPersistent("remote", pt)
	return nil
}

// cacheCreds decrypts the sealed credentials with gmk into the key cache.
func (a *App) cacheCreds(gmk []byte) {
	b, err := os.ReadFile(a.credsPath())
	if err != nil {
		return
	}
	var sc sealedCreds
	if json.Unmarshal(b, &sc) != nil {
		return
	}
	pt, err := vcrypto.Open(gmk, sc.Nonce, sc.CT, credsAD)
	if err != nil {
		return
	}
	_ = a.cache.PutPersistent("remote", pt)
	vcrypto.Wipe(pt)
}

// loadCreds returns sync credentials from the cache, or by unlocking the
// default group when prompt is set.
func (a *App) loadCreds(prompt bool) (*remote.Creds, error) {
	if !a.remoteConfigured() {
		return nil, fail(exitUsage, "sync is not set up: run `onism remote set`")
	}
	if b, err := a.cache.GetPersistent("remote"); err == nil {
		var c remote.Creds
		if json.Unmarshal(b, &c) == nil {
			return &c, nil
		}
	}
	def := a.defaultGroup()
	var gmk []byte
	var err error
	if prompt {
		gmk, err = a.gmk(def, a.interactive())
	} else {
		gmk, err = a.cache.Peek(def)
	}
	if err != nil {
		return nil, fail(exitLocked, "sync credentials are locked: unlock once (onism unlock)")
	}
	a.cacheCreds(gmk)
	b, err := a.cache.GetPersistent("remote")
	if err != nil {
		return nil, errors.New("could not read sync credentials")
	}
	var c remote.Creds
	return &c, json.Unmarshal(b, &c)
}

func (a *App) syncer(c *remote.Creds) (*remote.Syncer, error) {
	cl, err := remote.NewClient(*c)
	if err != nil {
		return nil, err
	}
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	return a.newSyncer(st.DeviceHex(), cl), nil
}

// peekGMK returns a group's key if it is unlocked here, without extending
// the auto-lock timer.
func (a *App) peekGMK(group string) []byte {
	if k, ok := a.gmks[group]; ok {
		return k
	}
	if k, err := a.cache.Peek(group); err == nil {
		return k
	}
	return nil
}

// newSyncer wires sync to the unlocked group keys, so it can tell genuine
// key files from forged ones and finish retirements (onism rekey).
func (a *App) newSyncer(dev string, cl *remote.Client) *remote.Syncer {
	// The workspace keys, read when the first entry is judged: after the key
	// files have come. Locked groups are only noted.
	var byID map[[16]byte][]byte
	locked := false
	return &remote.Syncer{
		Judge: func(data []byte, pos entry.Position) remote.Verdict {
			if byID == nil {
				byID = map[[16]byte][]byte{}
				for _, g := range keys.Groups(a.Home) {
					k := a.peekGMK(g)
					if k == nil {
						locked = true
						continue
					}
					wss, err := keys.LoadWorkspaces(a.Home, g, k)
					if err != nil {
						locked = true
						continue
					}
					for _, w := range wss {
						byID[w.ID] = w.Key
					}
				}
			}
			id, err := entry.PeekWorkspace(data)
			if errors.Is(err, entry.ErrFormat) {
				return remote.Forged
			}
			if err != nil {
				return remote.CantTell // a newer ONISM wrote it
			}
			wk, ok := byID[id]
			switch {
			case ok:
				// Any other error comes after the key opened it: it is genuine,
				// and has something in it that this version doesn't know.
				if _, err := entry.Decode(data, wk, pos); errors.Is(err, vcrypto.ErrDecrypt) {
					return remote.Forged
				}
				return remote.Genuine
			case locked:
				return remote.CantTell
			}
			return remote.NoSuchKey
		},
		Home: a.Home, Device: dev, C: cl,
		Check: func(group string, data []byte) keys.Verdict {
			k := a.peekGMK(group)
			if k == nil {
				return keys.Unknown
			}
			return keys.VerifyGroupFile(data, group, k)
		},
		Retired: func(group, id string) bool {
			k := a.peekGMK(group)
			return k != nil && keys.IsRetired(a.Home, group, k, id)
		},
	}
}

func (a *App) doSync(mode remote.Mode, prompt bool, timeout time.Duration) (remote.Result, error) {
	c, err := a.loadCreds(prompt)
	if err != nil {
		return remote.Result{}, err
	}
	s, err := a.syncer(c)
	if err != nil {
		return remote.Result{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	res, err := s.Run(ctx, mode)
	if err == nil && (res.Pulled > 0 || res.Keys > 0) {
		a.refreshAgendaQuiet()
	}
	return res, err
}

// autoPull runs before reads: a quick pull if the last one is over a minute
// old and credentials are available without asking. Failures are recorded in
// sync.json (shown by status) and never block the read.
func (a *App) autoPull() {
	if os.Getenv("VAULT_NO_AUTOSYNC") != "" || !a.remoteConfigured() {
		return
	}
	if time.Since(remote.LoadState(a.Home).LastPull) < time.Minute {
		return
	}
	if t := a.pullTried.Load(); t != 0 && time.Since(time.UnixMilli(t)) < time.Minute {
		return // the last try failed moments ago: don't stall every read on it
	}
	a.pullTried.Store(time.Now().UnixMilli())
	if _, err := a.cache.GetPersistent("remote"); err != nil {
		return
	}
	_, _ = a.doSync(remote.Pull, false, 5*time.Second)
}

// pushInBackground uploads new entries without making the user wait.
func (a *App) pushInBackground() {
	if os.Getenv("VAULT_NO_AUTOSYNC") != "" || !a.remoteConfigured() {
		return
	}
	if _, err := a.cache.GetPersistent("remote"); err != nil {
		return
	}
	cmd := exec.Command(a.self, "sync", "--push", "--quiet")
	cmd.SysProcAttr = desktop.OwnSession()
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func (a *App) cmdSync(args []string) error {
	fs, err := parseFlags(args, []string{"push", "pull", "quiet", "json"}, nil, map[string]string{"-q": "quiet"})
	if err != nil {
		return err
	}
	mode := remote.Both
	switch {
	case fs.b["push"] && !fs.b["pull"]:
		mode = remote.Push
	case fs.b["pull"] && !fs.b["push"]:
		mode = remote.Pull
	}
	quiet := fs.b["quiet"]
	if !a.remoteConfigured() {
		if quiet {
			return nil
		}
		return fail(exitUsage, "sync is not set up: run `onism remote set`")
	}
	res, err := a.doSync(mode, !quiet, 2*time.Minute)
	if err != nil {
		var ee *exitError
		if quiet && (errors.Is(err, fsutil.ErrBusy) || (errors.As(err, &ee) && ee.code == exitLocked)) {
			return nil // timer: try again next time
		}
		return err
	}
	if fs.b["json"] {
		return a.writeJSON(res)
	}
	for _, w := range res.Warnings {
		a.warn("%s", w)
	}
	if !quiet {
		fmt.Fprintf(a.out, "synced · pushed %d · pulled %d", res.Pushed, res.Pulled)
		if res.Restored > 0 {
			fmt.Fprintf(a.out, " · restored %d missing from the bucket", res.Restored)
		}
		if res.Keys > 0 {
			fmt.Fprintf(a.out, " · %d key files", res.Keys)
		}
		fmt.Fprintln(a.out)
	}
	return nil
}

// promptCreds asks for the R2 connection details.
func (a *App) promptCreds(fs *flagSet) (remote.Creds, error) {
	var c remote.Creds
	get := func(flag, prompt string) (string, error) {
		if v := fs.v[flag]; v != "" {
			return v, nil
		}
		v, err := a.readLine(prompt)
		if err != nil {
			return "", fail(exitNeedsTerminal, "needs a terminal (or pass --%s)", flag)
		}
		return strings.TrimSpace(v), nil
	}
	if fs.v["endpoint"] == "" {
		fmt.Fprintln(a.out, "You need a Cloudflare R2 bucket and an API token for it. Where to find each value: "+r2Guide)
	}
	acct, err := get("endpoint", "R2 account ID (or full endpoint URL): ")
	if err != nil {
		return c, err
	}
	c.Endpoint = remote.EndpointFromAccount(acct)
	if c.Bucket, err = get("bucket", "Bucket name: "); err != nil {
		return c, err
	}
	c.Bucket = remote.BucketName(c.Bucket)
	if c.AccessKey, err = get("access-key", "Access key ID: "); err != nil {
		return c, err
	}
	sec, err := a.readSecret("Secret access key: ")
	if err != nil {
		return c, fail(exitNeedsTerminal, "needs a terminal")
	}
	c.SecretKey = strings.TrimSpace(string(sec))
	c.Region = "auto"
	return c, nil
}

// checkCreds lists the bucket. If R2 says the bucket doesn't exist at this
// endpoint, it tries the same account's other jurisdictions (default, EU, US)
// and, when one has it, switches c to that endpoint.
func (a *App) checkCreds(c *remote.Creds) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	try := func(endpoint string) error {
		cc := *c
		cc.Endpoint = endpoint
		cl, err := remote.NewClient(cc)
		if err != nil {
			return err
		}
		return cl.Check(ctx)
	}
	err := try(c.Endpoint)
	if errors.Is(err, remote.ErrNoBucket) {
		for _, alt := range remote.R2Jurisdictions(c.Endpoint) {
			if try(alt) == nil {
				c.Endpoint = alt
				return nil
			}
		}
		return fmt.Errorf("there is no bucket named %q in this Cloudflare account. Check its name in your bucket list, and that the Account ID is of the account it's in", c.Bucket)
	}
	return err
}

// checkConnect is checkCreds for a device that will also send its changes:
// the token must be able to write, and a bucket that already holds someone
// else's vault (or this person's other one, started separately) is refused:
// two vaults in one bucket would replace each other's key files. vault tells
// whether the bucket has one. gmk is the default group's key, nil if unknown.
func (a *App) checkConnect(c *remote.Creds, gmk []byte) (vault bool, err error) {
	if err := a.checkCreds(c); err != nil {
		return false, err
	}
	cl, err := remote.NewClient(*c)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if err := cl.CheckWrite(ctx); err != nil {
		return false, err
	}
	def := a.defaultGroup()
	b, err := cl.GroupFile(ctx, def)
	switch {
	case errors.Is(err, remote.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	// A device that already syncs may be mending a damaged bucket.
	if gmk != nil && !a.remoteConfigured() && keys.VerifyGroupFile(b, def, gmk) == keys.Invalid {
		return true, errOtherVault
	}
	return true, nil
}

var errOtherVault = errors.New("this bucket already has another ONISM vault in it. To keep the items on this device, make a new, empty bucket for them. To have the other vault here instead, this device would have to start over with \"I already use ONISM on another device\"")

func (a *App) cmdRemote(args []string) error {
	sub := "show"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	fs, err := parseFlags(args, nil, []string{"endpoint", "bucket", "access-key"}, nil)
	if err != nil {
		return err
	}
	switch sub {
	case "set":
		gmk, err := a.gmk(a.defaultGroup(), true)
		if err != nil {
			return err
		}
		c, err := a.promptCreds(fs)
		if err != nil {
			return err
		}
		if _, err := a.checkConnect(&c, gmk); err != nil {
			return err
		}
		if err := a.saveCreds(gmk, c); err != nil {
			return err
		}
		fmt.Fprintln(a.out, "sync set up; first sync…")
		res, err := a.doSync(remote.Both, true, 5*time.Minute)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.out, "synced · pushed %d · pulled %d\n", res.Pushed, res.Pulled)
		return nil
	case "show":
		if !a.remoteConfigured() {
			fmt.Fprintln(a.out, "sync: not set up (onism remote set)")
			return nil
		}
		st := remote.LoadState(a.Home)
		c, err := a.loadCreds(true)
		if err == nil {
			ak := c.AccessKey
			if len(ak) > 6 {
				ak = ak[:4] + "…" + ak[len(ak)-2:]
			}
			fmt.Fprintf(a.out, "endpoint  %s\nbucket    %s\nkey id    %s\n", c.Endpoint, c.Bucket, ak)
		}
		fmt.Fprintf(a.out, "pushed    %d\nlast sync %s\n", st.Pushed, fmtTime(st.LastSync))
		if st.LastErr != "" {
			fmt.Fprintln(a.out, "error     "+a.sty.red(st.LastErr))
		}
		return nil
	case "rm":
		_ = os.Remove(a.credsPath())
		a.cache.ClearPersistent("remote")
		if st := remote.LoadState(a.Home); st.LastErr != "" {
			st.LastErr = "" // it was about the sync that is gone
			_ = st.Save(a.Home)
		}
		fmt.Fprintln(a.out, "sync credentials removed from this device (the bucket is untouched)")
		return nil
	}
	return fail(exitUsage, "usage: onism remote [show | set | rm]")
}

// r2Guide is the step-by-step guide for the bucket and the token.
const r2Guide = "https://github.com/iammhador/onism/blob/master/docs/SYNC-CLOUDFLARE-R2.md"

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.Local().Format("Mon 02 Jan 3:04:05 PM")
}

// joinVault sets this device up from the bucket: pull the key files, unlock
// with the existing passphrase, then pull everything.
func (a *App) joinVault(fs *flagSet) error {
	if len(keys.Groups(a.Home)) > 0 {
		return fail(exitUsage, "this device already has a vault at %s", a.Home)
	}
	fmt.Fprintln(a.out, "Joining an existing vault from R2. This device gets its own new id.")
	c, err := a.promptCreds(fs)
	if err != nil {
		return err
	}
	n, err := a.joinWith(c, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "joined · %d items · device %s\n", n, a.st.DeviceHex())
	return nil
}

// joinWith pulls the vault from the bucket and unlocks it, with pass or (when
// pass is nil) by prompting. It returns the number of items.
func (a *App) joinWith(c remote.Creds, pass []byte) (n int, err error) {
	// Key files from an attempt that failed go again, so the next one starts
	// clean. Keys that were already here stay.
	keyDir := filepath.Join(a.Home, "keys")
	if _, e := os.Stat(keyDir); errors.Is(e, os.ErrNotExist) {
		defer func() {
			if err != nil {
				_ = os.RemoveAll(keyDir)
			}
		}()
	}
	if err := a.checkCreds(&c); err != nil {
		return 0, err
	}
	cl, _ := remote.NewClient(c)
	s := a.newSyncer(a.st.DeviceHex(), cl)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := s.Run(ctx, remote.Pull); err != nil {
		return 0, err
	}
	if len(keys.Groups(a.Home)) == 0 {
		return 0, fail(exitErr, "this bucket is empty: there is no ONISM vault in it yet. On the device that has your items, connect sync first (Settings → Sync, or onism remote set), then try again here")
	}
	def := a.defaultGroup()
	var gmk []byte
	if pass == nil {
		gmk, err = a.gmk(def, true)
	} else {
		gmk, err = keys.UnlockGroup(a.Home, def, pass)
		if err == nil {
			_ = a.cache.Put(def, gmk)
			a.gmks[def] = gmk
		}
	}
	if err != nil {
		return 0, err
	}
	if err := a.saveCreds(gmk, c); err != nil {
		return 0, err
	}
	vs, _, _, err := a.views(false)
	if err != nil {
		return 0, err
	}
	return len(live(vs)), nil
}
