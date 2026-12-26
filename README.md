<div align="center">
  <img src="src/web/public/icons/icon.svg" alt="" width="140">
  <h1>ImmichUpload</h1>
  <p>Let your family add photos to an <a href="https://immich.app">Immich</a> album without showing them everyone else's.</p>
</div>

> [!IMPORTANT]
> **Unofficial community project.** Not affiliated with or endorsed by Immich or FUTO.
> Immich is a trademark of FUTO.

<img src="docs/screenshots.png" alt="On a phone: signing in, photos being uploaded and earlier uploads by day">

## Why?

Grandma has a digital photo frame that shows an Immich album, for example with [ImmichFrame](https://github.com/immichFrame/ImmichFrame). The whole family should be able to send photos to it.

Immich can share an album with a link and a password and allow uploads. But everyone with that link can also look through all the photos in the album, at any time and from anywhere. Not everybody wants that for the pictures they send to Grandma. Seeing them on the frame while visiting her is fine, having permanent access to them is not.

The only way around that in Immich itself is a separate album and link for every person.

With ImmichUpload, everyone can add photos to the album but only sees what they uploaded themselves.

## Features

- One link and one password for the whole family, no Immich accounts needed
- Sign in once per device. The sign-in is tied to that device: copied cookies do not work anywhere else.
- Can be installed as an app on Android and iOS, and appears in the Android share menu
- Uploads photos and videos and continues after a lost connection
- Mark your favorites with a heart and find them again in their own tab
- Looks like Immich, light and dark, in English and German. Missing your language? Feel free to open a pull request and [add a translation](#contributing).

## Setup

1. Create an Immich user just for the uploads and share the album with it as an **editor**. Give it a storage quota, so nobody can fill up your disk. You can use your own account instead, but then the API key has access to all your photos.
2. As that user, create an API key with the permissions `album.read`, `albumAsset.create`, `asset.upload` and `asset.view`.
3. Download [`docker-compose.yml`](docker-compose.yml) and [`.env.example`](.env.example), rename the latter to `.env` and fill it in.
4. Run `docker compose up -d` and point your reverse proxy at port 8080. HTTPS is required, except on `localhost`.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `IMMICH_URL` | required | Address of Immich, for example `http://immich-server:2283` |
| `IMMICH_API_KEY` | required | The API key from step 2 |
| `IMMICH_ALBUM_ID` | required | Last part of the album's address: `/albums/<ID>` |
| `UPLOAD_PASSWORD` | required | Password for your family. If the page can be reached from the internet, use a long one, such as four random words |
| `APP_TITLE` | `ImmichUpload` | Name of the page and the app |
| `APP_LANGUAGE` | `en` | `en` or `de` |
| `SHOW_VERSION` | `true` | `false` hides the "i" at the top of the page that shows the version |
| `MAX_FILE_SIZE_MB` | `4096` | Largest allowed file |
| `CHUNK_SIZE_MB` | `16` | Files are uploaded in pieces of this size. Has to be below the limit of your proxy |
| `TRUST_PROXY` | `false` | `true` behind a reverse proxy that sets `X-Forwarded-For` and `X-Forwarded-Proto`. The compose file does this. Port 8080 must then only be reachable through the proxy |

Add `_FILE` to a name to read the value from a file, such as a Docker secret.

## Managing devices

```sh
docker exec immichupload immichupload devices       # who is signed in
docker exec immichupload immichupload uploads       # who uploaded what
docker exec immichupload immichupload revoke <id>   # sign out a device
docker exec immichupload immichupload revoke-all    # sign out everyone
```

Changing `UPLOAD_PASSWORD` signs out all devices. Whoever signs in again with the new password, on the same device and with the same name, still sees their earlier uploads.

`docker logs immichupload` shows who signed in, every upload and whatever went wrong.

## Contributing

You need Go and Node.js. Build the interface with `npm ci && npm run build` in `src/web`, then the server with `go build`. `go test ./...` runs the tests.

To add a language, copy [`src/web/locales/en.json`](src/web/locales/en.json) and translate it.

## License

[AGPL-3.0](LICENSE). Includes [Google Sans](src/web/public/fonts/OFL.txt) (OFL) and [Material Design Icons](https://pictogrammers.com/library/mdi/) (Apache 2.0). The icon is inspired by ImmichFrame. The licenses of all included libraries are served by the app at `/licenses.txt`.
