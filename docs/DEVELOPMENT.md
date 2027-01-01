# Building and releasing MeshDeck

Setting up, running without a radio and the settings are in the [README](../README.md#development).

Build the web page once before running the server or its tests. It goes into `server/internal/web/dist`, which is built into the Go program.

## Test

```sh
cd ui && npm ci && npm run build      # also checks the types
cd ../server && go vet ./... && go test ./...
```

The tests use a fake node, so no radio is needed. GitHub runs the same commands for every push and pull request.

Before a release, also try a real node: connecting, a message with a delivery receipt, and a short discovery scan that is cancelled halfway. Check afterwards that the node's own settings are back.

## Release

Umbrel reads `umbrel-app.yml` and `docker-compose.yml` straight from `main`, but the image they name is only made when the tag is pushed. So push the tag first and `main` last:

1. Raise the version in **two** places: `version` in `agoeee-meshdeck/umbrel-app.yml`, and the image tag in `agoeee-meshdeck/docker-compose.yml`.
2. Write `releaseNotes` in `umbrel-app.yml`.
3. Commit, but do not push `main` yet. Push only the tag: `git tag vX.Y.Z && git push origin vX.Y.Z`.
4. Wait for **Build image** under Actions to finish. It tests the code and makes `ghcr.io/agoeee/meshdeck:X.Y.Z` for Intel and ARM.
5. Push `main`. Umbrel offers the update once it has refreshed the store.

If `main` goes first, Umbrel can offer an update whose image does not exist yet, and installing it fails until the build is done.

`main` also makes an image called `latest`. Umbrel does not use it.

## Updating the Meshtastic protobufs

They are copied into `server/api/meshtastic`. `UPSTREAM_COMMIT` says which version, and `PATCHES.md` what was changed.

1. Copy the new `.proto` files from [meshtastic/protobufs](https://github.com/meshtastic/protobufs).
2. Apply the change in `PATCHES.md` again. Without it, two messages get the same name in Go.
3. Generate the `.pb.go` files again with `protoc` and `protoc-gen-go`. The version used is written at the top of each one.
4. Update `UPSTREAM_COMMIT`.
5. Compare `internal/phy/phy.go` with the firmware, in case regions or presets changed.
6. Run the tests and open the Configuration pages: new settings show up there by themselves.

## Publishing under another account

1. Replace `agoeee` in `umbrel-app-store.yml`, in the folder name `agoeee-meshdeck`, and in the `id`, addresses and `APP_HOST` in that folder's two files. Umbrel requires the app's ID to start with the store's ID.
2. Change the `image:` line in `docker-compose.yml` to `ghcr.io/<owner>/meshdeck`.
3. Push a tag and wait for the image.
4. Make the image public: **Packages → meshdeck → Package settings → Change visibility → Public**. Umbrel cannot download a private one.

## License

MeshDeck is GPL-3.0, like RepeaterTastic, which its page and Meshtastic client build on. The protobufs have their own license in `server/api/meshtastic/LICENSE`.
