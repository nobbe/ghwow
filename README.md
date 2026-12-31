# ghwow

Install and update World of Warcraft addons straight from GitHub, with a small window, a command
line, and a sync that keeps your addons the same on every computer.

![ghwow](docs/screenshot.png)

Many addons for the "Forever" clients (and others) live on GitHub only, not on CurseForge. ghwow
finds them, installs them from a release or from the repository, and keeps them up to date. It does
not need an account of its own: it uses GitHub.

*ghwow is not affiliated with or endorsed by Blizzard Entertainment. World of Warcraft is a
trademark of Blizzard Entertainment.*

## What it does

- **Modules**: when you open an installed addon, ghwow looks whether other addons require it (such as the boss modules of BigWigs) and shows *Install modules (3) ...* only if there are some you do not have. The answer is remembered for a week, and the search needs a GitHub login. `ghwow modules BigWigs` does the same by hand.
- **Find addons on GitHub** (the *Find addons* tab): search by name or topic, results ordered by
  stars, with a description, the author and the addon's icon. Star the ones you like.
- **Install and update**: from the latest release, or from the default branch when there is none. Only
  the folders the addon needs are fetched (a repository with big data files is not downloaded whole).
  One addon, or *Update all*, with a progress bar. A repository without a release has not been through
  the packager, so the libraries its `.pkgmeta` lists under `externals` are not in it: ghwow fetches
  those that are on GitHub (at the tag, commit or branch the `.pkgmeta` names, never over a folder the
  repository carries itself) and says which ones it could not get (svn and other hosts). A release is
  used as it is.
- **Several clients**: Wine/Lutris prefixes with one or more clients each (retail, classic, Forever...),
  each with its own list of addons.
- **Uninstalled clients**: when the game has been removed from a client's folder but its `Interface` and
  `WTF` are still there, ghwow says so and leaves the folder alone (an `interface = N` on the client
  overrides that). Take it off with **Remove client** in the window or `ghwow remove-client
  PREFIX/CLIENT`: no files are touched, the addon list and the synced settings are kept, and they come
  back when the client is added again (the synced settings win over what a fresh game has written).
- **Updates on their own**: when Battle.net starts (the window or `ghwow watch` is running, and/or a
  Lutris pre-launch hook), or when the window opens. Both can be turned off.
  Watching only happens while ghwow runs (the window, or `ghwow watch`). When a sync moves something
  (settings or the addon list) ghwow says so in one line: a desktop message (`notify-send` on Linux, a
  toast on Windows). A sync that moves nothing says nothing.
- **Sync between computers** through a private GitHub repository (or a folder that Syncthing or
  Nextcloud keeps in step): the addon list, the program's settings, and, if you want, the addons' own
  settings (`SavedVariables`). That covers addons you installed by hand too: they are listed under
  *My addons* marked "no GitHub source known" (ghwow never updates or removes them), and their settings follow
  you to the clients that have them. When the addon's own `.toc` points to a GitHub repository
  (`X-Website` and the like) and that repository has the addon's folder, ghwow adds it by itself when
  the window opens (or, when the .toc says nothing, the same repository is on the list of another client of yours, which the sync brings; you must be logged in to GitHub; it says so on the status line and in
  `ghwow.log`): the addon itself tells where it comes from. Otherwise you press *Find it on GitHub ...* on the addon, and ghwow searches for
  repositories with a folder of the same name and offers them (it does not search by itself: GitHub gives searches a small quota); a name
  found that way is never added without you pressing *Add*, because anyone can publish a repository
  with any name. If an addon you add would replace a folder ghwow did not install
  (one you put there by hand, or another addon's), nothing is changed until you say so: the window asks,
  and `ghwow add` / `ghwow update` need `--overwrite`.
- **Remove** an addon from the list and from the disk.

## Install

Download the file for your system from the
[releases](../../releases), unpack it and run `ghwow`. It is one program: the window, the command line
and the hooks are the same file.

Or build it (Go 1.27 or newer):

```
make build        # -> bin/ghwow
```

On Linux the first start puts an icon and a menu entry under `~/.local/share`.

Every hour (the window while it is open, the hook and the watcher when they show a message) ghwow asks GitHub whether a newer ghwow has been released and says so at the top,
with an **Upgrade** button. Nothing is installed until you press it. The button downloads the archive
for your system from the release, checks it against the `SHA256SUMS` of that release, and replaces
the program that is running; start ghwow again to use the new one. (The checksum tells a broken
download from a whole one. It is not a signature: releases are not signed yet.) Turn the look
off with "Look for a newer ghwow" in the settings. On the command line, `ghwow self-update --check`
tells and `ghwow self-update` upgrades. A build from source (no version) never upgrades itself.

## First use

Start `ghwow`. With no config yet the window looks for your game itself (Wine and Lutris prefixes,
Bottles, Proton, a Windows or macOS install), lists the clients it finds, and you tick the ones to
manage. You can also type the folder of a client yourself.

From the command line instead:

```
ghwow init --dir "/path/to/World of Warcraft/_forever_/Interface/AddOns"
```

The config is `~/.config/ghwow/addons.toml` and the state is kept under `~/.local/share/ghwow`.
Choose a client with `--prefix NAME --client NAME`, or `--all`.

## Command line

```
ghwow list                  the addons of each client
ghwow check                 what is new, changes nothing
ghwow update [names]        update all, or the named
ghwow add OWNER/REPO        add an addon and install it
ghwow remove NAME           uninstall it and take it off the list
ghwow remove-client KEY     take a client (PREFIX/CLIENT) out of the config, no files touched
ghwow search WORDS          find addons (--install 1,3 adds some of what it finds)
ghwow modules FOLDER        find addons that need an installed addon, e.g. the modules of BigWigs
ghwow star REPO...          star addons on GitHub (unstar takes it away)
ghwow watch                 update when Battle.net starts; send the settings up when the game closes
ghwow sync [pull|push|status|setup]
ghwow hook install|remove|status    the Lutris pre-launch command
ghwow self-update [--check] upgrade ghwow itself (--check only tells if a newer one is out)
```

## Syncing

```
ghwow sync setup --repo OWNER/NAME     # or --dir FOLDER
ghwow sync
```

The sync keeps one list per prefix, under the prefix's name. If the prefixes of two computers are
called differently (`battlenet` on one, `default` on the other), ghwow joins them by itself: when the
sync target has no list under this prefix's name and exactly one list that no other prefix here
uses, the prefix shares that one (it writes `sync_name = "battlenet"` under `[[prefix]]` in
`addons.toml`; the prefix's own name, and what is kept under it, stay). That happens at the first
sync, in the hooks, and when the window opens. With several lists to choose from it does nothing:
set `sync_name` yourself.

Settings files over 2 MB (the big databases of addons like Details) are not synced: GitHub refuses
big files, and one of them would stop all the others. `ghwow sync` says which were left out; the file
stays as it is on each computer.

`ghwow verify [names]` (and the Verify button) compares the files of the addons ghwow installed with
what the install put there, and says which addons have files that were changed or lost; it changes
nothing (`ghwow update --force <addon>`, or Reinstall in the window, fetches an addon again). Files an
addon adds to its own folder later are not damage. SavedVariables are not looked at: they are kept
in WTF, not in the addon's folder. Addons installed before ghwow recorded files have nothing to
compare with until they are installed again.

Every account folder of a client (`WTF/Account/...`) is synced, side by side (the sync target holds a hash of the folder name, not the name), and each goes to the
account folder of the same name on your other computers (Blizzard names them alike on all of them).
An account folder a computer does not have is skipped there. Settings that an older ghwow sent,
without an account name, are taken to be those of the only account folder, if the computer has just one.
Note that an older ghwow does not understand the new names: update ghwow on all your computers.

Use a **private** repository. The addons' own settings hold account and character names and addon
data, so ghwow only sends them to a repository that is private (and checks that it is). The
settings dialog (the cog) tells you whether GitHub is set up well enough for this: that you are
logged in, that the login may use private repositories, and that the repository exists, is private
and can be written to. If something is missing it can log you in through the browser, and create
the repository for you (private) if you press the button.

## GitHub login

ghwow uses, in this order: `GITHUB_TOKEN` or `GH_TOKEN`, the login of the
[GitHub CLI](https://cli.github.com) (`gh auth login`), and a login that ghwow saved itself.
The *Log in to GitHub* button in the settings dialog needs no `gh`: it shows a code to type on
github.com, through ghwow's own GitHub App. That app only reaches the repositories it is installed
on, so install it on your sync repository alone: on GitHub's page choose *Only select repositories* and pick that one (GitHub offers *All repositories* first; do not take it). The dialog has a button for that page. If the
repository is not there yet, the dialog can create it (private) and then opens the page to install
the app on it.
Without a token it still works for public data, at GitHub's low anonymous rate limit. To star
addons and to sync through a private repository it needs a login. The `gh` login gives the `repo`
permission, which reaches all your private repositories; a token you make yourself can be narrower
(a fine-grained token with *Contents: read and write* on the sync repository only).

## Lutris

`ghwow hook install` adds a pre-launch command to the Lutris games of the prefix, so the addons are
brought up to date before the game starts, and the settings are sent up after it closes. Whether it
updates is the *Update addons when Battle.net starts* setting.

## Settings

The cog in the window: update addons automatically; update when Battle.net starts; sync the addons'
own settings; look for a newer ghwow. The two about updating are part of what is synced, so they are the
same on all your computers.
What ghwow did and how long it took is written to `ghwow.log` in its state folder.

## License

MIT, see [LICENSE](LICENSE).
