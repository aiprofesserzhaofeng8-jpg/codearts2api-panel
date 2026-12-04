package releaseinfo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type RollbackVersion struct {
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"published_at"`
}

func (c *Checker) RollbackVersions(ctx context.Context) ([]RollbackVersion, error) {
	c.historyMu.Lock()
	defer c.historyMu.Unlock()
	if time.Now().Before(c.historyExpires) {
		return c.history, nil
	}
	base, _, _ := strings.Cut(c.Current, "-local.")
	current, ok := parse(base)
	if !ok {
		return nil, fmt.Errorf("开发版本无法比较")
	}
	versions := []RollbackVersion{}
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=15", Repository)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	resp.Body.Close()
	if err != nil || len(raw) > 8<<20 || resp.StatusCode != 200 {
		return nil, fmt.Errorf("获取正式版本失败")
	}
	var rows []struct {
		Tag               string    `json:"tag_name"`
		Published         time.Time `json:"published_at"`
		Draft, Prerelease bool
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		v, ok := parse(r.Tag)
		if !ok || !strings.HasPrefix(r.Tag, "v") || r.Draft || r.Prerelease || slices.Compare(v[:], current[:]) >= 0 {
			continue
		}
		versions = append(versions, RollbackVersion{r.Tag, r.Published})
	}
	slices.SortFunc(versions, func(a, b RollbackVersion) int {
		x, _ := parse(a.Version)
		y, _ := parse(b.Version)
		return slices.Compare(y[:], x[:])
	})
	versions = slices.CompactFunc(versions, func(a, b RollbackVersion) bool { return a.Version == b.Version })
	c.history = versions[:min(len(versions), 3)]
	c.historyExpires = time.Now().Add(time.Minute)
	return c.history, nil
}
