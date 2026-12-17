// Package breach checks passwords against the Have I Been Pwned list of
// passwords seen in data breaches, without revealing them: for each password
// only the first 5 hex characters of its SHA-1 hash are sent ("range"
// search, k-anonymity). The service answers with every leaked hash that
// starts with them, and the match happens here. Responses are padded so
// their size doesn't hint at the prefix either.
package breach

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Endpoint is the range API; tests point it at a local server.
var Endpoint = "https://api.pwnedpasswords.com/range/"

const workers = 6

// Counts returns, for each password, how often it appears in known breaches
// (0: not found). On any network error it returns that error.
func Counts(ctx context.Context, c *http.Client, passwords []string) ([]int, error) {
	out := make([]int, len(passwords))
	byPrefix := map[string][]int{} // "5BAA6" → indexes of passwords with that prefix
	suffix := make([]string, len(passwords))
	for i, p := range passwords {
		h := sha1.Sum([]byte(p))
		x := strings.ToUpper(hex.EncodeToString(h[:]))
		byPrefix[x[:5]] = append(byPrefix[x[:5]], i)
		suffix[i] = x[5:]
	}
	prefixes := make(chan string)
	var (
		mu       sync.Mutex
		firstErr error
		wg       sync.WaitGroup
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pre := range prefixes {
				found, err := fetch(ctx, c, pre)
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
				} else {
					for _, i := range byPrefix[pre] {
						out[i] = found[suffix[i]]
					}
				}
				mu.Unlock()
			}
		}()
	}
	for pre := range byPrefix {
		select {
		case prefixes <- pre:
		case <-ctx.Done():
		}
	}
	close(prefixes)
	wg.Wait()
	if firstErr == nil {
		firstErr = ctx.Err()
	}
	return out, firstErr
}

// fetch asks for one 5-character prefix and returns suffix → count.
func fetch(ctx context.Context, c *http.Client, prefix string) (map[string]int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Endpoint+prefix, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Add-Padding", "true")
	req.Header.Set("User-Agent", "onism-password-check")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("can't reach the leak check service: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("leak check service answered %s", resp.Status)
	}
	found := map[string]int{}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		suf, n, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if !ok {
			continue
		}
		cnt, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil || cnt <= 0 { // padding rows have count 0
			continue
		}
		found[strings.ToUpper(suf)] = cnt
	}
	return found, sc.Err()
}
