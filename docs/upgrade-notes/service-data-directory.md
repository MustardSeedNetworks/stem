- **Linux, if you gave the stem service a `STEM_DATA_DIR` of its own:** the service no longer starts with another data directory than `/var/lib/stem`, because an update would copy and restore the wrong one. The installation says so, and changes nothing in your directory. Your data stays where it is. To go on using it:
  1. Stop the service: `sudo systemctl stop stem`.
  2. Make your directory appear at `/var/lib/stem`: mount its disk there, or bind the directory with `sudo mount --bind /your/directory /var/lib/stem`. Add it to `/etc/fstab`, so that it is there after a restart too.
  3. Remove the `STEM_DATA_DIR` line from `/etc/stem/environment`, or from the file you made with `sudo systemctl edit stem`.
  4. Start the service: `sudo systemctl start stem`.
