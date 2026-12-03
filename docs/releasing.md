# Releasing

A release is made by pushing a tag, and only that way. There is no
release from a branch or from the Actions page.

1. Merge the release pull request into `main` (squash). It carries the
   version in `internal/server/openapi.json` and a
   `## vX.Y.Z — YYYY-MM-DD` section at the top of `CHANGELOG.md`.
2. Wait for `ci` on `main` to pass.
3. Tag the merge commit and push the tag once:

   ```sh
   git fetch origin && git tag vX.Y.Z origin/main && git push origin vX.Y.Z
   ```

The tag push runs two workflows on the tagged commit:

- `ci`: the same gates as on a pull request.
- `release`: checks that the tag looks like `v1.2.3`, is on `main` and has
  its CHANGELOG section; runs gofmt, vet and the tests; builds the archives
  with `scripts/dist.sh` (reproducible: `-trimpath`, no cgo); writes the SBOM;
  signs `SHA256SUMS` with cosign (keyless; the certificate names
  `release.yml@refs/tags/vX.Y.Z`); and publishes the GitHub release with the
  CHANGELOG section as its notes.

Releases are never deleted: every published version stays downloadable,
including those under an earlier license (see LICENSE).

Check a release afterwards with the commands in the README
("Verifying downloads").
