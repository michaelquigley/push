package feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	"github.com/michaelquigley/df/dd"
)

const (
	githubApi   = "https://api.github.com"
	jsonType    = "application/vnd.github+json"
	binaryType  = "application/octet-stream" // asks for a release asset's content, not its metadata
	runsPerPage = 100
	// GitHub returns at most 1,000 results for a filtered listing of runs.
	maxRunPages = 10
)

// githubClient reads from the GitHub API. A token given to a request is sent to the API's own host
// and nowhere else.
type githubClient struct {
	api  string
	http *http.Client
}

type repository struct {
	FullName string
}

type workflowRun struct {
	Id             int64
	RunNumber      int64
	Event          string
	Conclusion     string
	HeadBranch     string
	HeadSha        string
	Repository     repository
	HeadRepository repository
	DisplayTitle   string
	HtmlUrl        string
	CreatedAt      string
}

type artifact struct {
	Id      int64
	Name    string
	Expired bool
	Digest  string
}

type release struct {
	TagName     string
	Draft       bool
	Prerelease  bool
	HtmlUrl     string
	PublishedAt string
	Assets      []releaseAsset
}

type releaseAsset struct {
	Id     int64
	Name   string
	Digest string
}

// statusError is an answer from GitHub other than 200.
type statusError struct {
	code int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("GitHub answered %d %s", e.code, http.StatusText(e.code))
}

func newGithubClient(api string) *githubClient {
	return &githubClient{
		api: api,
		http: &http.Client{
			// Go keeps authorization on a redirect to a subdomain or another port. a download's
			// redirect carries its own signature, so only the API's exact origin may see the token.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("too many redirects")
				}
				if req.URL.Scheme+"://"+req.URL.Host != api {
					req.Header.Del("Authorization")
				}
				return nil
			},
		},
	}
}

// successfulRuns lists the workflow's successful push runs, newest first, as far back as the first
// page that reaches a run already published.
func (g *githubClient) successfulRuns(ctx context.Context, token, repo, workflow string, published int64) ([]workflowRun, error) {
	var runs []workflowRun
	for page := 1; page <= maxRunPages; page++ {
		var listing struct {
			WorkflowRuns []workflowRun
		}
		path := fmt.Sprintf("/repos/%s/actions/workflows/%s/runs?event=push&status=success&per_page=%d&page=%d", repo, workflow, runsPerPage, page)
		if err := g.getJson(ctx, token, path, &listing); err != nil {
			return nil, err
		}
		reached := false
		for _, run := range listing.WorkflowRuns {
			reached = reached || run.RunNumber <= published
		}
		runs = append(runs, listing.WorkflowRuns...)
		if reached || len(listing.WorkflowRuns) < runsPerPage {
			break
		}
	}
	return runs, nil
}

// artifacts lists the run's artifacts with exactly the given name.
func (g *githubClient) artifacts(ctx context.Context, token, repo string, runId int64, name string) ([]artifact, error) {
	var listing struct {
		Artifacts []artifact
	}
	path := fmt.Sprintf("/repos/%s/actions/runs/%d/artifacts?per_page=100&name=%s", repo, runId, url.QueryEscape(name))
	if err := g.getJson(ctx, token, path, &listing); err != nil {
		return nil, err
	}
	var named []artifact
	for _, a := range listing.Artifacts {
		if a.Name == name {
			named = append(named, a)
		}
	}
	return named, nil
}

// latestRelease returns the release GitHub marks Latest, or nil when nothing is published.
func (g *githubClient) latestRelease(ctx context.Context, repo string) (*release, error) {
	rel := &release{}
	err := g.getJson(ctx, "", fmt.Sprintf("/repos/%s/releases/latest", repo), rel)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rel, nil
}

// download writes the body at path to dst and checks it against GitHub's digest.
func (g *githubClient) download(ctx context.Context, token, path, accept, digest, dst string) error {
	resp, err := g.get(ctx, token, path, accept)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return fmt.Errorf("downloading '%s': %w", path, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := "sha256:" + hex.EncodeToString(h.Sum(nil)); got != digest {
		return fmt.Errorf("downloading '%s': the content is '%s', not GitHub's digest '%s'", path, got, digest)
	}
	return nil
}

func (g *githubClient) getJson(ctx context.Context, token, path string, target any) error {
	resp, err := g.get(ctx, token, path, jsonType)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return fmt.Errorf("reading '%s': %w", path, err)
	}
	// GitHub sends null for an absent branch or digest, which dd refuses to bind.
	dropNulls(data)
	if err := dd.Bind(target, data); err != nil {
		return fmt.Errorf("reading '%s': %w", path, err)
	}
	return nil
}

// get requests an API path. Errors name that path and never a URL, since the one a download is
// redirected to is signed.
func (g *githubClient) get(ctx context.Context, token, path, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.api+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		var withUrl *url.Error
		if errors.As(err, &withUrl) {
			err = withUrl.Err
		}
		return nil, fmt.Errorf("requesting '%s': %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("requesting '%s': %w", path, &statusError{code: resp.StatusCode})
	}
	return resp, nil
}

func dropNulls(value any) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if item == nil {
				delete(v, key)
			} else {
				dropNulls(item)
			}
		}
	case []any:
		for _, item := range v {
			dropNulls(item)
		}
	}
}
