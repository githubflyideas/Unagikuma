# Releasing

A release is made by pushing a tag, and only that way. There is no
release from a branch or from the Actions page.

1. Merge the release pull request into `main` (squash). It carries the
   version in `internal/server/openapi.json` and a
   `## vX.Y.Z — YYYY-MM-DD` section at the top of `CHANGELOG.md`.
2. Wait for `ci` on `main` to pass.
3. Tag the merge commit — it must still be the tip of `main` — and push
   the tag once:

   ```sh
   git fetch origin && git tag vX.Y.Z origin/main && git push origin vX.Y.Z
   ```

The tag push runs the `release` workflow only (ci.yml ignores `v*`
tags so the same tests are not started twice). That workflow:

- first checks, with `scripts/release-guard.sh`, that the tag looks like
  `v1.2.3`, *is exactly the tip of `main`* (an older commit on `main`
  is refused), is newer than every published GitHub release (a failed
  lookup of the releases refuses the tag), and matches the OpenAPI
  `info.version` and the CHANGELOG section;
- then calls the full `ci` workflow (gofmt, vet, race tests, lint,
  govulncheck, the browser end-to-end tests, and the Windows
  tests; the darwin archives are cross-compiled on Linux and
  vetted with `GOOS=darwin`, so no billed macOS runner can block
  a release) and waits for every job to pass;
- checks again that the tag is on `main` (main may have moved on
  during CI; that is fine) and the rest as above;
- builds the archives with `scripts/dist.sh` (reproducible:
  `-trimpath`, no cgo); writes the SBOM; signs `SHA256SUMS` with
  cosign (keyless; the certificate names
  `release.yml@refs/tags/vX.Y.Z`); and publishes the GitHub release
  with the CHANGELOG section as its notes.

A tag can also be made on github.com by publishing a release for it. If
that release has no files yet, the guard lets it through and the workflow
adds the files and, when the text is empty, the notes. A release that
already has files stops the tag.

A failing CI job cancels the publish: the release job has `needs: ci`,
so it does not start if any CI job is red. That is enforced in the
workflow itself, not only by waiting for `ci` on `main` before the
tag is pushed.

Releases are never deleted: every published version stays downloadable,
including those under an earlier license (see LICENSE).

Check a release afterwards with the commands in the README
("Verifying downloads").
