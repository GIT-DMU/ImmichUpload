<div align="center">
  <img src="public/icons/icon.svg" alt="" width="140">
  <h1>ImmichUpload</h1>
  <p>Send your family one link. They sign in once and add their photos and videos to your <a href="https://immich.app">Immich</a> album.</p>
</div>

<img src="docs/screenshots.png" alt="Sign-in, a finished upload and files from the share menu on a phone">

- **One album.** You choose it in the configuration. Nobody can change or delete photos through this page.
- **Browse your own uploads.** Each device can look at what it uploaded itself, but not at anything else in the album.
- **One sign-in per device.** After that the device stays signed in until you sign it out.
- **Installs like an app** on Android and iOS. On Android it also shows up in the gallery's share menu.
- **Made for phones on bad connections.** Files are sent in pieces and continue where they stopped.
- **Looks like Immich**, light and dark. Available in English and German, [more are easy to add](#translations).
- **Small.** One Go binary with the Vue interface built in. The image contains nothing else, not even a shell.

Not affiliated with Immich. Tested with Immich 3.

## Setup

1. In Immich, create the album. Its ID is the last part of its address: `/albums/<ID>`.
2. In Immich, open **Account settings > API keys** and create a key with only these permissions:
   `album.read`, `albumAsset.create`, `asset.upload`, `asset.view`. Without `asset.view` the page is upload only. Uploaded photos belong to the user who owns the key.
3. Copy [`docker-compose.yml`](docker-compose.yml) and [`.env.example`](.env.example) (as `.env`), fill in the values and run `docker compose up -d`.
4. Point your reverse proxy at port 8080. Use HTTPS: without it, phones cannot install the app.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `IMMICH_URL` | required | Address of Immich as seen from the container |
| `IMMICH_API_KEY` | required | API key, see above |
| `IMMICH_ALBUM_ID` | required | ID of the album |
| `UPLOAD_PASSWORD` | required | Password for your family, at least 8 characters |
| `APP_TITLE` | `ImmichUpload` | Name of the page and the app |
| `APP_LANGUAGE` | `en` | Language of the page: `en` or `de`. The server does not start with a language it has no translation for |
| `TRUST_PROXY` | `false` | Set to `true` behind a reverse proxy that sets `X-Forwarded-For` and `X-Forwarded-Proto`. Leave it off otherwise, or clients can forge their address |
| `MAX_FILE_SIZE_MB` | `4096` | Largest allowed file |
| `CHUNK_SIZE_MB` | `16` | Size of the pieces. Must be below the request limit of your proxy (Cloudflare: 100 MB) |
| `PORT` | `8080` | Port inside the container |

To read a value from a file, for example a Docker secret, add `_FILE` to the name: `IMMICH_API_KEY_FILE=/run/secrets/immich_key`.

## Managing devices

```sh
docker exec immichupload immichupload devices        # who is signed in
docker exec immichupload immichupload uploads 20     # who uploaded what
docker exec immichupload immichupload revoke <id>    # sign out one device
docker exec immichupload immichupload revoke-all     # sign out everyone
```

Changing `UPLOAD_PASSWORD` only affects new sign-ins. If the password got into the wrong hands, change it and run `revoke-all`.

## Security

- The Immich API key stays on the server. Browsers never get to see it.
- Each device gets its own random 256-bit token in an `HttpOnly`, `SameSite=Strict` cookie, which scripts cannot read. The database only contains the token's hash. Devices that were away for 400 days are signed out.
- Browsers limit cookies to 400 days. Every visit extends that, so only devices unused for over a year have to sign in again.
- Ten wrong passwords block an address for 15 minutes. A limit across all addresses slows down distributed guessing.
- `asset.view` lets the server read all photos of the key's owner. It only passes on what the asking device uploaded itself.
- Names are entered by the users themselves. They help you tell devices apart but prove nothing.
- Files from the Android share menu are only uploaded after a tap on “Add”, because other websites can send files the same way.
- If someone uploads an exact copy of a photo that is already in the library of the key's owner, Immich does not store it twice. The existing photo is added to the album instead.
- For extra protection, give the API key to a separate Immich user who is only an editor of this album. Then even a stolen key does not open your own library.
- Anyone with the password can fill up your storage, so choose a good one.

## Good to know

- On an iPhone, the installed app may ask for the password once more, because iOS separates it from Safari.
- Signing in again counts as a new device, so its list of earlier uploads starts empty. The photos themselves stay in the album.
- Phones pause web pages in the background. The page has to stay open while it uploads and keeps the screen on where the browser allows it.
- Android browsers may remove the location from photos before the page gets them. Choosing the photos through the file manager avoids that.

## Development

Needs Go 1.27 and Node.js 26. The server is in `internal/app`, the interface (Vue 3, TypeScript) in `web`.

```sh
cd web && npm ci && npm run build && cd ..   # the interface becomes part of the binary
go test ./...                                # runs against a stand-in for Immich
go build && ./immichupload                   # with the variables above set
```

`npm run dev` in `web` serves the interface with live reload and expects the server on port 8080.

## Translations

Each language is one JSON file in [`web/locales`](web/locales). To add one, copy `en.json`, name it after the language code (`fr.json`) and translate the texts. Keep the `{placeholders}`. Where a text has the forms `one` and `other`, you can add the [other plural forms](https://developer.mozilla.org/docs/Web/JavaScript/Reference/Global_Objects/Intl/PluralRules/select) your language has. `go test ./web` tells you if something is missing.

## License

[AGPL-3.0](LICENSE), like Immich. The [Google Sans](public/fonts/OFL.txt) font is licensed under the SIL Open Font License, the [Material Design Icons](https://pictogrammers.com/library/mdi/) under Apache 2.0. The app icon follows the idea of the [ImmichFrame](https://github.com/immichFrame/ImmichFrame) logo.
