- **Linux, if you gave the stem service a `STEM_DATA_DIR` of its own:** the service no longer starts with another data directory than `/var/lib/stem`, because an update would copy and restore the wrong one. The installation says so, and changes nothing in your directory. Your data stays where it is. To go on using it:
  1. Stop the service: `sudo systemctl stop stem`.
  2. Make your directory appear at `/var/lib/stem`: mount its disk there, or bind the directory with `sudo mount --bind /your/directory /var/lib/stem`. For a bind, add the line `/your/directory /var/lib/stem none bind 0 0` to `/etc/fstab`, so that it is there after a restart too.
  3. Remove the `STEM_DATA_DIR` line from `/etc/stem/environment`, or from the file you made with `sudo systemctl edit stem`.
  4. Start the service: `sudo systemctl start stem`.

  **Automatic updates fail until you have done this.** The service goes back to the release before and keeps running on your directory. Then the next scheduled run closes the failed update, and the one after it installs this release.
- **macOS, if you gave the stem service a `STEM_DATA_DIR` of its own in `/Library/LaunchDaemons/com.stem.plist`:** the package writes that file anew at every update, so your setting is gone after this one, and the service runs on `/usr/local/stem`. Your directory is left as it is. If you add the setting again, the service stops as soon as it starts and stays stopped; the reason is in `/usr/local/stem/logs/stem.error.log`. To go on with the data from your directory, with this release installed:
  1. Stop the service: `sudo launchctl bootout system/com.stem`.
  2. Remove the `STEM_DATA_DIR` line and its value from the file, if you added them again.
  3. Pack your directory's data: `sudo STEM_DATA_DIR=/your/directory stem backup -o stem-data.tar.gz`.
  4. Put it in place: `sudo stem restore stem-data.tar.gz`.
  5. Start the service: `sudo launchctl bootstrap system /Library/LaunchDaemons/com.stem.plist`.

  API tokens, and campaigns that have yet to start, do not come along.
