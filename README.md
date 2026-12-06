# sharemaster

A terminal app for managing NFS exports and Samba shares on an Ubuntu server. It runs over SSH on a headless box, no web panel, and it uses the normal distro packages (nfs-kernel-server, samba) and their usual config files. It's meant to to get a small home NAS going quickly. It only changes the parts of /etc/exports and smb.conf it needs, so comments and anything you edited by hand stay put.

## What it does

- Add, edit and remove NFS exports
- Add, edit and remove Samba shares
- Turn NFSv3 and NFSv4 on or off. With v3 on, mountd, statd and lockd get fixed ports so a firewall can allow them.
- "Many devices" mode for a folder that a bunch of phones, TVs and laptops use. They all sign in with one shared account and every file ends up owned by it, over NFS and Samba both.
- Two presets, General and Media library

Nothing changes right away. Edits pile up as pending changes, and the Apply screen shows a diff of each file and any commands it will run (useradd, mkdir and so on) before anything is touched. When you apply, it backs up each config file next to the original (keeps the last 5), checks smb.conf with testparm, writes the files and reloads smbd / re-exports NFS. If a reload fails it puts the old files back.

Exports in /etc/exports.d, and exports that give different clients different options, are shown but can't be edited.

## Requirements

- Ubuntu 24.04 or 26.04 LTS, or something based on them like Linux Mint 22
- amd64
- root

It won't start on anything else.

## Building

Needs Go 1.26.

```
make build    # static binary at dist/sharemaster
make test
```

Copy dist/sharemaster to the server and run `sudo ./sharemaster`.

`make run-dev` runs it on any Linux machine against sample config files in a temp folder. Commands get recorded instead of run, so nothing on your system changes.

## Keys

Arrows move, Tab switches between the tab bar, the main panel and the Apply button, Enter or Space picks, Esc goes back, Ctrl+C quits (it asks first if you have pending changes). There are no letter shortcuts, so typing in the wrong place can't set anything off.

## Status

Work in progress. NFS and Samba shares work. Still to do: Samba users, service control and the firewall (ufw), a list of connected clients, restoring backups, and a .deb package.
