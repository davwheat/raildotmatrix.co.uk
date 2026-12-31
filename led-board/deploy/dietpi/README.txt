Raildotmatrix departure board
============================

Each image drives a HUB75 LED matrix or an SSD1322 OLED. Choose the image
for your Raspberry Pi:

- rpi1: Pi Zero, Zero W and Pi 1. LED panels might flicker on these.
- rpi234: Pi Zero 2 W, Pi 2 v1.2, Pi 3, Pi 4 and Pi 400
- rpi5: Pi 5 and Pi 500

The Pi 2 v1.1 is not supported.

Flash the .img.xz using Raspberry Pi Imager (Use custom) or balenaEtcher.
Skip Imager's OS customisation. Before first boot, set your console/SSH
password in dietpi.txt: AUTO_SETUP_GLOBAL_PASSWORD. Set the Wi-Fi country
with AUTO_SETUP_NET_WIFI_COUNTRY_CODE (default GB).

1. Connect the panels and power on. Setup works without internet access.
2. Join Wi-Fi network DepartureBoard. Password: DotMatrix
3. Open http://192.168.4.1 and sign in. Board password: DotMatrix
4. Follow the setup steps: choose a new board password, check the panel
   layout and colours on the board, enter your station's three-letter
   code, and connect the Pi to your Wi-Fi network.
5. Join that network on your device and open http://departureboard.local.

The hotspot returns if the Wi-Fi connection fails. Ethernet uses DHCP.
If mDNS is unavailable, use the Pi's IP address shown on the LED display
or in your router's connected devices.

Until you choose a station, the LED matrix shows the hotspot name and
password. When a device joins the hotspot, it changes to setup URLs.
When the last device leaves, it returns to the name/password prompt.
On your home network, it shows departureboard.local and the assigned IP.

If the board loses its Wi-Fi network later, it shows "Wi-Fi connection
lost" and the hotspot name and password. Join the hotspot and choose a
network again.

The GUI edits all board and panel settings, validates them and restarts
the display. Device settings let you change the web password, restart
the display and run setup again. The hotspot password remains DotMatrix.

Updates: in Updates, choose stable releases, prereleases or development
builds, and when to check. The board downloads only the files that
changed. An update never changes your settings, and stops if it would
replace a system file that was edited on the board.

Manual configuration is also supported: departure-board.toml is at the
root of this partition (/boot/firmware/departure-board.toml on the Pi).
The default is two chained 128x64 panels, with no station set. Edit the
panel settings before boot if needed. Brightness changes apply live;
restart the service or reboot for other manual changes. Shut down before
removing the card to edit it on another computer.

To use a 256x64 SSD1322 OLED instead of LED panels, make these changes
before the first boot: add dtparam=spi=on to config.txt at the root of
this partition, and set display = "ssd1322" and your station's crs in
departure-board.toml. For the wiring, see "Use an SSD1322 OLED display"
in led-board/README.md in the source repository.

Logs: journalctl -u departure-board -u departure-board-manager -f
Restart display: systemctl restart departure-board
Reset web password: remove /var/lib/departure-board/password.json and
restart departure-board-manager. The default becomes DotMatrix again.

Source and documentation: https://github.com/davwheat/raildotmatrix.co.uk
