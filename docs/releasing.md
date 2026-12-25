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

## macOS signing and notarization

What the archives hold today (checked on v3.9.47): a bare command-line
binary in a `.tar.gz`, not an `.app`, `.pkg` or `.dmg`. The arm64 binary
carries only the ad-hoc signature the Go linker writes (identifier
`a.out`, no certificate, no hardened runtime); the amd64 binary carries
no signature at all. Neither is notarized.

What macOS does with them:

- Downloaded with a browser (Safari, Chrome, Firefox) the archive gets
  the `com.apple.quarantine` mark, and unpacking it in Finder passes the
  mark on to the binary. Gatekeeper then blocks the first start ("Apple
  could not verify…"). Since macOS 15, right-click › Open no longer gets
  past it; the user has to try once and then click *Open Anyway* under
  System Settings › Privacy & Security, or remove the mark with
  `xattr -d com.apple.quarantine ./unagikuma`.
- Fetched with `curl`, `wget` or `gh release download`, nothing sets the
  mark and the binary starts at once (arm64 needs a signature to run at
  all; the ad-hoc one is enough there).

To ship notarized binaries the release workflow signs and notarizes them
itself, on its Linux runner, with
[rcodesign](https://github.com/indygreg/apple-platform-rs) (pinned by
checksum in `release.yml`). It does this only when these repository
secrets exist; without them the release is built exactly as before:

| Secret | What it is |
|---|---|
| `MACOS_SIGN_P12_BASE64` | A *Developer ID Application* certificate with its private key, exported as `.p12` and base64-encoded |
| `MACOS_SIGN_P12_PASSWORD` | The password of that `.p12` |
| `MACOS_NOTARY_API_KEY_JSON` | An App Store Connect API key (role *Developer*), as the JSON file `rcodesign encode-app-store-connect-api-key <issuer-id> <key-id> AuthKey_<key-id>.p8` writes |

All three come from a paid Apple Developer Program membership. The
certificate is made under Certificates, Identifiers & Profiles (only the
Account Holder can create a Developer ID certificate); the API key under
App Store Connect › Users and Access › Integrations. Keep them in a
protected environment if the repository has other writers.

`scripts/dist.sh` then calls `scripts/macos-sign.sh` for each darwin
binary before archiving it, so `SHA256SUMS` and its cosign signature
cover the signed file. The script signs with the hardened runtime and
Apple's timestamp, zips the binary, submits it and waits for Apple's
answer; a rejected submission fails the release.

Two limits stay:

- A bare binary cannot have its notarization ticket stapled to it (only
  `.app`, `.dmg` and `.pkg` can). Gatekeeper looks the ticket up online on
  the first start; a Mac without internet access still blocks it. A
  signed `.pkg` (it needs a second certificate, *Developer ID
  Installer*) or a `.dmg` can carry the ticket, if that matters.
- A signature has a timestamp, so a signed binary is no longer
  byte-for-byte reproducible from the source. The unsigned build still is;
  comparing a rebuild with a release then means comparing the code, not
  the file.

