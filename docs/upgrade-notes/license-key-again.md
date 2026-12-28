**If you use a license key or a trial:**

- **Enter your license key again after this update,** in **Settings > License** or with `sudo stem license --activate <KEY>`. Until then Stem runs on the Free edition.
- A trial that is running ends with this update and cannot be started again. Without a key, run `sudo stem license --deactivate` to remove the notice about it.
- From now on a new network card, MAC address or host name no longer ends a license. The Device ID shown with the license changes once.
- If you undo this update after entering the key, Stem runs on the Free edition until you enter the key once more on the earlier version. Enter it again after the next update.
- A backup made before this update restores everything except a working license. Enter the key again after restoring it.
- **Linux:** a host or container needs a valid `/etc/machine-id` for a license. Stem says how to add one if it is missing.
