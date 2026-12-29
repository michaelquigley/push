// Package feed imports a project's GitHub builds into a push depot: the newest successful workflow
// run into one entry, the published stable release into another.
package feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/michaelquigley/df/dl"
)

const (
	feedPlatform = "linux-amd64" // in artifact and archive names, and the depot's platform directory
	feedTarget   = "linux/amd64" // the same platform as a build record writes it
	fetchTimeout = 2 * time.Minute
	keepBuilds   = 5
	downloadName = ".download" // in staging, where no configured binary can have this name
)

// Feed is one poll of every configured source.
type Feed struct {
	cfg     *Config
	github  *githubClient
	timeout time.Duration
}

// source is one depot entry and where its builds come from. fetch leaves a verified binary at the
// given staging directory's binary name, or returns nil when there is nothing new.
type source struct {
	entry  string
	binary string
	fetch  func(ctx context.Context, current *publication, staging string) (*publication, error)
}

// New returns a Feed over the public GitHub API.
func New(cfg *Config) *Feed {
	return &Feed{cfg: cfg, github: newGithubClient(githubApi), timeout: fetchTimeout}
}

// Run polls each source once. A source that fails keeps its last good build and does not stop the
// others. Run then returns an error.
func (f *Feed) Run() error {
	// an absent depot is an unmounted one, and creating it would hide that.
	info, err := os.Stat(f.cfg.Depot)
	if err != nil {
		return fmt.Errorf("depot is not reachable: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("depot '%s' is not a directory", f.cfg.Depot)
	}

	sources := f.sources()
	failed := 0
	for _, src := range sources {
		if err := f.poll(src); err != nil {
			dl.Errorf("'%s': %v", src.entry, err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d sources failed", failed, len(sources))
	}
	return nil
}

func (f *Feed) sources() []source {
	var sources []source
	for _, project := range f.cfg.Feeds {
		if project.Ci != "" {
			sources = append(sources, source{project.Ci, project.Binary, func(ctx context.Context, current *publication, staging string) (*publication, error) {
				return f.fetchCi(ctx, project, current, staging)
			}})
		}
		if project.Release != "" {
			sources = append(sources, source{project.Release, project.Binary, func(ctx context.Context, current *publication, staging string) (*publication, error) {
				return f.fetchRelease(ctx, project, current, staging)
			}})
		}
	}
	return sources
}

func (f *Feed) poll(src source) error {
	current, err := currentPublication(f.cfg.Depot, src.entry)
	if err != nil {
		return err
	}
	staging, err := os.MkdirTemp("", "push-feed-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	next, err := src.fetch(ctx, current, staging)
	if err != nil {
		return err
	}
	if next == nil {
		if current == nil {
			dl.Infof("'%s': no build yet, waiting for the first", src.entry)
		} else {
			dl.Debugf("'%s': nothing newer than '%s'", src.entry, current.Source)
		}
		return nil
	}
	if err := publish(f.cfg.Depot, src.entry, src.binary, filepath.Join(staging, src.binary), next, current); err != nil {
		return err
	}
	dl.Infof("'%s': published '%s' as '%s' from '%s'", src.entry, next.Version, next.Short, next.Source)
	return nil
}

// fetchCi takes the highest numbered successful run of main or a version tag that supplied a build.
// The number alone decides. A tag, a late finish or a rerun gets no preference.
func (f *Feed) fetchCi(ctx context.Context, project ProjectConfig, current *publication, staging string) (*publication, error) {
	token, err := readToken(f.cfg.GithubTokenFile)
	if err != nil {
		return nil, err
	}
	var published int64
	if current != nil {
		published = current.RunNumber
	}
	runs, err := f.github.successfulRuns(ctx, token, project.Repository, project.Workflow, published)
	if err != nil {
		return nil, err
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunNumber > runs[j].RunNumber })

	artifactName := project.Binary + "-" + feedPlatform
	for _, run := range runs {
		if run.RunNumber <= published {
			break
		}
		if !qualifies(run, project.Repository) {
			continue
		}
		artifacts, err := f.github.artifacts(ctx, token, project.Repository, run.Id, artifactName)
		if err != nil {
			return nil, err
		}
		if len(artifacts) == 0 {
			continue
		}
		next, err := f.fetchArtifact(ctx, token, project, run, artifacts, staging)
		if err != nil {
			return nil, fmt.Errorf("run %d: %w", run.RunNumber, err)
		}
		return next, nil
	}
	return nil, nil
}

// qualifies shortlists a run. The API gives a branch and a tag the same bare name, so a branch
// called v2 passes here and only the build record's full ref can turn it away.
func qualifies(run workflowRun, repo string) bool {
	return run.Event == "push" && run.Conclusion == "success" &&
		strings.EqualFold(run.Repository.FullName, repo) && strings.EqualFold(run.HeadRepository.FullName, repo) &&
		(run.HeadBranch == "main" || strings.HasPrefix(run.HeadBranch, "v"))
}

func (f *Feed) fetchArtifact(ctx context.Context, token string, project ProjectConfig, run workflowRun, artifacts []artifact, staging string) (*publication, error) {
	found := artifacts[0]
	if len(artifacts) > 1 {
		return nil, fmt.Errorf("%d artifacts are named '%s'", len(artifacts), found.Name)
	}
	if found.Expired {
		return nil, fmt.Errorf("the artifact '%s' has expired", found.Name)
	}
	zipPath := filepath.Join(staging, downloadName)
	path := fmt.Sprintf("/repos/%s/actions/artifacts/%d/zip", project.Repository, found.Id)
	if err := f.github.download(ctx, token, path, jsonType, found.Digest, zipPath); err != nil {
		return nil, err
	}
	build, err := extractFromZip(zipPath, found.Name+".tar.gz", project.Binary, filepath.Join(staging, project.Binary))
	if err != nil {
		return nil, err
	}
	ref := "refs/tags/" + run.HeadBranch
	if run.HeadBranch == "main" {
		ref = "refs/heads/main"
	}
	if err := build.verify(ref); err != nil {
		return nil, err
	}
	if build.Commit != run.HeadSha {
		return nil, fmt.Errorf("the build is of commit '%s', not the run's '%s'", build.Commit, run.HeadSha)
	}
	next := newPublication(build)
	next.Message, next.Time, next.Source, next.RunNumber = run.DisplayTitle, run.CreatedAt, run.HtmlUrl, run.RunNumber
	return next, nil
}

// fetchRelease takes the release GitHub marks Latest. It asks anonymously, so that a bad token stops
// CI builds alone.
func (f *Feed) fetchRelease(ctx context.Context, project ProjectConfig, current *publication, staging string) (*publication, error) {
	rel, err := f.github.latestRelease(ctx, project.Repository)
	if err != nil {
		return nil, err
	}
	if rel == nil {
		if current != nil {
			return nil, errors.New("GitHub no longer has a published release")
		}
		return nil, nil
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("the release '%s' is a draft or a prerelease", rel.TagName)
	}

	name := project.releaseArchive(rel.TagName)
	var asset *releaseAsset
	for i := range rel.Assets {
		if rel.Assets[i].Name == name {
			asset = &rel.Assets[i]
		}
	}
	if asset == nil {
		return nil, fmt.Errorf("the release '%s' has no '%s'", rel.TagName, name)
	}
	if current != nil && current.AssetId == asset.Id {
		return nil, nil
	}

	archivePath := filepath.Join(staging, downloadName)
	path := fmt.Sprintf("/repos/%s/releases/assets/%d", project.Repository, asset.Id)
	if err := f.github.download(ctx, "", path, binaryType, asset.Digest, archivePath); err != nil {
		return nil, err
	}
	archive, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	next, err := extractRelease(archive, project, rel.TagName, filepath.Join(staging, project.Binary))
	if err != nil {
		return nil, err
	}
	next.Message, next.Time, next.Source, next.AssetId = "release "+rel.TagName, rel.PublishedAt, rel.HtmlUrl, asset.Id
	return next, nil
}

// extractRelease writes the binary to dst and says what the release published. An archive that the
// config names by asset has no build record, and GitHub's account of the release stands in for it.
func extractRelease(archive io.Reader, project ProjectConfig, tag, dst string) (*publication, error) {
	ref := "refs/tags/" + tag
	if project.Asset != "" {
		if err := extractFromTarball(archive, project.Binary, dst, nil); err != nil {
			return nil, err
		}
		return &publication{Version: tag, Ref: ref, Target: feedTarget}, nil
	}
	build := &buildRecord{}
	if err := extractFromTarball(archive, project.Binary, dst, build); err != nil {
		return nil, err
	}
	if err := build.verify(ref); err != nil {
		return nil, err
	}
	return newPublication(build), nil
}

func readToken(path string) (string, error) {
	if path == "" {
		return "", errors.New("CI builds need github_token_file, and it is not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading github_token_file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("github_token_file '%s' is empty", path)
	}
	return token, nil
}
