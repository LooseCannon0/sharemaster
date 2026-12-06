# sharemaster

A terminal app for managing NFS exports, Samba shares and Samba users on an Ubuntu server. It runs over SSH on a headless box, no web panel, and it uses the normal distro packages (nfs-kernel-server, samba) and their usual config files. It's meant to to get a small home NAS going quickly. It only changes the parts of /etc/exports and smb.conf it needs, so comments and anything you edited by hand stay put.

## What it does

- Add, edit and remove NFS exports
- Add, edit and remove Samba shares
- Add Samba users, change their passwords, turn them on and off, remove them. A new user can be an existing Linux account or a new one that can't log in to the server, and you can tick which groups it joins. Removing a Samba user leaves the Linux account alone.
- Turn NFSv3 and NFSv4 on or off. With v3 on, mountd, statd and lockd get fixed ports so a firewall can allow them.
- "Many devices" mode for a folder that a bunch of phones, TVs and laptops use. They all sign in with one shared account and every file ends up owned by it, over NFS and Samba both.
- Two presets, General and Media library
- Start, stop and restart the NFS server, rpcbind and Samba, and pick whether they start at boot
- Install the NFS server or Samba the first time you need it, so a box that only does NFS never gets Samba

Share and user changes don't happen right away. Edits pile up as pending changes, and the Apply screen shows a diff of each file and any commands it will run (useradd, mkdir and so on) before anything is touched. When you apply, it backs up each config file next to the original (keeps the last 5), checks smb.conf with testparm, writes the files and reloads smbd / re-exports NFS. If a reload fails it puts the old files back. Passwords only live in memory until then and never show up on screen or in the command list. Service actions and installs are different: they run as soon as you confirm them.

Exports in /etc/exports.d, and exports that give different clients different options, are shown but can't be edited.

## Requirements

- Ubuntu 24.04 or 26.04 LTS, or something based on them like Linux Mint 22
- amd64
- root

It won't start on anything else.

## Installing

Grab the .deb and install it on the server:

```
sudo apt install ./sharemaster_0.1.0_amd64.deb
sudo sharemaster
```

There's also a tarball with just the binary, the man page and the licenses if you'd rather copy it over yourself.

## Building

Needs Go 1.26.

```
make build      # static binary at dist/sharemaster
make test
make package    # .deb and tarball in dist/
```

`make package` uses nfpm through `go run`, so the first run downloads it. Until there's a vX.Y.Z tag the version is 0.1.0~git<commit>.

`make run-dev` runs it on any Linux machine against sample config files in a temp folder. Commands get recorded instead of run, so nothing on your system changes.

## Keys

Arrows move, Tab switches between the tab bar, the main panel and the Apply button, Enter or Space picks, Esc goes back, Ctrl+C quits (it asks first if you have pending changes). There are no letter shortcuts, so typing in the wrong place can't set anything off.

## Status

Work in progress. Shares, Samba users, services and the .deb all work and have been run on 24.04 and 26.04. Still to do: opening ports in ufw, a list of connected clients, restoring backups from inside the app, and the Samba hardening hint.

## License

None picked yet, so all rights reserved for now. The package includes the licenses of the Go libraries built into the binary.
