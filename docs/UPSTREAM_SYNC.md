# Upstream sync automation

This fork keeps its features as a patch series on top of
`EchoMusicApp/Desktop`. `.github/workflows/sync-upstream.yml` runs every day at
06:00 UTC (and can be started manually with `workflow_dispatch`):

1. Fetches `origin/main` (upstream `EchoMusicApp/Desktop`).
2. Creates `sync/upstream-<run id>` from that commit.
3. Replays `patches/custom/*.patch` with `git am --3way`.
4. Applies the existing `dux-go` Windows patch through
   `scripts/dux-go-modfile.sh`, then runs `go build ./...` and the feature
   package tests.
5. Pushes the branch and opens a pull request targeting `port-stems-canvas`
   using the `SYNC_PAT` secret.

Nothing is merged automatically. If a patch conflicts or a test fails, the
workflow fails the run with an annotation pointing at the log instead of
force-updating the feature branch. Because the repository does not allow
`GITHUB_TOKEN` to open pull requests, PR creation uses a PAT with `workflow`
scope stored as the `SYNC_PAT` repository secret.

## Branch layout

- `main` (fork default) holds the workflow and the patch series, so scheduled
  runs can find them.
- `port-stems-canvas` holds the working feature branch and is the PR base.
- `sync/upstream-*` branches are disposable; one PR is opened per run.

## Adding a new feature to the automation

After committing a change on `port-stems-canvas`, regenerate the series and
publish it to both branches:

```sh
git checkout port-stems-canvas
rm patches/custom/*.patch
git format-patch origin/main..HEAD -o patches/custom
git add patches/custom && git commit -m "chore(sync): refresh custom patch series"
git checkout main
git checkout port-stems-canvas -- patches/custom
git commit -m "chore(sync): refresh custom patch series"
git push fork port-stems-canvas main
```

If a future upstream release already contains one of the changes, delete the
corresponding patch file instead of keeping a patch that will conflict.

## Releases

The release workflow is unchanged: publishing a tag still builds and uploads
all platform assets. The sync workflow only opens PRs; it never creates or
updates a release.
