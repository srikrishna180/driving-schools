# Drive Academy for iPhone

The staff app: today's lessons, the diary, the learner list, and what a
staff member records about a lesson once it has been and gone.

It talks to the Go app's JSON API (`internal/web/apiv1.go`) over an
`Authorization: Bearer` token. Everything it can do, the web dashboard can
do — the point of the app is that the dashboard is on a laptop and the
instructor is standing beside a car.

## Running it

The project is **generated** from `project.yml`. The `.xcodeproj` is
committed so that opening the app needs nothing installed first, but it is
generated output: change `project.yml` and regenerate rather than editing
project settings in Xcode, or the next regeneration throws your change
away.

```bash
open ios/DriveAcademy.xcodeproj
```

```bash
brew install xcodegen && cd ios && xcodegen generate
```

Regenerate after adding a file. Everything under `ios/DriveAcademy` is in
the target automatically; nothing has to be ticked.

Start the server it talks to, from the repository root:

```bash
set -a && . ./.env.local && set +a && go run ./cmd/server
```

That listens on 5173, which is the app's default. If you run it on another
port, change the address on the app's own **Settings** tab (the field is on
the sign-in screen too, because a build pointed at the wrong server cannot
reach Settings).

In the simulator, `localhost` is the Mac, so this works with no extra
setup. **On a real iPhone it is not** — the phone's own localhost is the
phone. Put your Mac's LAN address in the Settings field instead
(`http://192.168.x.x:5173`), with both on the same Wi-Fi.

`NSAllowsLocalNetworking` is set in the generated Info.plist so plain
`http` to a development machine is allowed. It is the narrow key, not
`NSAllowsArbitraryLoads`: a production build pointed at
`https://www.driveacademy.au` needs no exception at all.

Sign in with a staff address. On the development database every account's
password is `123`; `owner@owner.com` is the owner and `inst1@inst1.com` an
instructor — worth signing in as both, since the Learners tab is built only
for an owner.

## Putting it on your own phone

Nobody can do this part for you — the signing identity is yours.

1. Plug the iPhone in and trust the Mac.
2. Open `DriveAcademy.xcodeproj`, select the **DriveAcademy** target →
   **Signing & Capabilities**.
3. Tick *Automatically manage signing* and pick your **Team**. A free
   Apple ID works; it just means the app expires after seven days and has
   to be re-run.
4. The bundle identifier is `au.driveacademy.staff`. A free account may
   refuse it if somebody else has registered it — change it to anything
   unique, e.g. `au.driveacademy.staff.yourname`.
5. Choose the phone in the destination menu and press Run.
6. The first launch is refused until you trust the certificate: on the
   phone, Settings → General → VPN & Device Management → your Apple ID →
   Trust.

Point the Settings tab at your Mac's LAN address, or at the live site once
the API is deployed.

## Shape

```
DriveAcademy/
  Model/Lesson.swift        what the API says, and nothing else
  Networking/API.swift      nine endpoints, URLSession, typed failures
  Networking/Session.swift  who is signed in, and the only token reader
  Networking/Keychain.swift the token's home — not UserDefaults
  Views/                    one file per screen
```

Two decisions worth knowing before changing anything:

**Times are never parsed.** The server stores wall-clock strings in the
school's timezone — `"2026-08-27T09:00"`, with no zone in them — and sends
both the raw string and a formatted label, plus whether the lesson is in
the past. The app renders what it is given. A `DateFormatter` here would
read those strings in the phone's timezone and put every lesson an hour or
ten out, which is the oldest bug in this product.

**The server decides what you may see, every time.** The Learners tab is
hidden for an instructor, but hiding it is not the control: the endpoint
answers 404 for them. Likewise the lesson actions are hidden on a
colleague's lesson *and* refused by the server. Nothing here should be the
only thing standing between somebody and a record.

No app icon yet: there is no artwork for one, and a placeholder is worse
than the blank the system draws.
