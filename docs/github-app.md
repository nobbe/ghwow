# Registering ghwow's GitHub App

ghwow can log in through the browser (the device flow) without the `gh` tool, but only with a
GitHub App's client id. This is done once, by the maintainer; users never see it.

```
go run ./tools/ghapp            # add -org NAME for an organization, -name for another app name
```

It opens a page that sends the app's manifest to GitHub. Confirm the app there (the program
says who the app's owner is: check that it is you). GitHub sends the
browser back to the program (on 127.0.0.1), which prints the client id. The client secret, the
private key and the webhook secret that GitHub hands out with the app are not read or kept; ghwow
needs none of them. The page it serves is at an address nobody can guess, only the browser that
opened it can answer, and requests for any other host name are refused, so another web page cannot
slip in its own app.

The app asks for the least the sync needs: **Contents: read and write** and the metadata every app
can read. A user token from the app only reaches the repositories the app is installed on, which is
the point: install it on the sync repository alone: choose *Only select repositories*, because GitHub offers *All repositories* first.

Then, by hand (the manifest cannot do these):

1. Open the app's settings page (printed) and tick **Enable Device Flow**.
2. Put the client id in `DeviceClientID` in `internal/github/auth.go` (done for the app "ghwow"; a
   fork with its own app can use `GHWOW_CLIENT_ID`).
3. Install the app on the sync repository: `https://github.com/apps/<slug>/installations/new`.

`-starring` also asks for the permission to star repositories for the user. Whether a manifest may
ask for it was not confirmed; without it, starring needs the `gh` login or a token.

Creating the sync repository: the window's *Create private repo* button works with the app login if
the app has **Administration: read and write** (`-create-repos`, on by default in the manifest). That is
a strong permission on the repositories the app is installed on, so it is a choice: without it
(`-create-repos=false`) the button reports that the app may not create repositories, and the user
makes an empty private repository instead. A repository that was just created also has to have the
app installed on it, once; the window opens the installation page for that.

An app that is already registered gets the permission in its settings (Permissions & events >
Repository permissions > Administration), and each installation has to accept the change.

An app login's tokens expire and are renewed by ghwow.
