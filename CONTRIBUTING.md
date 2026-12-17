# Helping with ONISM

Thank you for wanting to help. You don't have to write code: a clear bug report, or a better sentence in a guide, helps too.

## Report a bug or an idea

Open an [issue](https://github.com/iammhador/onism/issues/new/choose). **Never paste a password, a key, your passphrase or a file from your ONISM folder.** For a security problem, use the private way in [SECURITY.md](SECURITY.md).

## Change the code

For anything bigger than a small fix, open an issue first. It would be a pity if you did work that doesn't fit.

1. You need `git`, `make` and the Go version in [go.mod](go.mod) or newer. For the web lint also Node.js 22 or newer.
2. Build and test:

   ```
   make build                  # writes bin/onism
   make test                   # go vet and all tests
   tests/web-lint/run.sh       # finds names in the page's scripts that don't exist
   make website                # builds the whole website in dist/site: the product page, the demo and the documentation
   tests/public-check.sh       # finds secrets and private addresses in the files
   ```

3. **Try it with test data, never with your own vault.** Give it its own folders and its own port:

   ```
   export VAULT_HOME=/tmp/onism-test/data VAULT_CONFIG=/tmp/onism-test/config.toml
   bin/onism init
   bin/onism serve --open --port 8899
   ```

   `go run ./cmd/vault-fakes3` starts a pretend bucket, so you can test sync without Cloudflare.

4. Open a pull request. Say what changes for the person who uses ONISM, and how you tested it.

## Where things are

| Folder | What |
|---|---|
| `cmd/vault` | the program (`onism`) |
| `internal/vcrypto`, `internal/keys`, `internal/store` | encryption, keys, storage |
| `internal/remote` | sync |
| `internal/cli` | commands and the app's API |
| `internal/serve/web` | the web app: plain JavaScript, no build step |
| `internal/sshx`, `internal/monitor` | servers |
| `demo`, `cmd/demo`, `internal/demo` | the online demo: its page, its start, its made-up servers and data |
| `docs/manual`, `docs/site` | the documentation, and the small program that turns it into a website. The order of the pages is in `docs/manual/nav.txt` |
| `android` | the Android app ([README](android/README.md)) |
| `integrations` | systemd, Omarchy, Termux |
| `docs/SPEC.md` | the format of the data. Read it before you touch storage or sync. |

## Please keep to this

- **Old data must stay readable.** A change to the format needs an issue first.
- **No home-made encryption.**
- **Few dependencies.** A new one needs a good reason. Add it to [THIRD_PARTY.md](THIRD_PARTY.md) with its licence.
- Add a test when you fix a bug.
- Write messages in the app in short, plain words that say what to do.
- Use made-up names in examples and tests: `webshop`, `acme`, `Sam`, `example.com`, `203.0.113.10`.
- Did you change how something works? Change its page in `docs/manual` too, with the same button names as in the app.
- Did you change `docs/GUIDE.md`? Run `make build`. It copies the guide into the app, and a test checks that the two are the same.

## Licence

ONISM is under the [GNU GPL, version 3](LICENSE). When you send a change, you agree that it is published under the same licence, and that you have the right to give it.
