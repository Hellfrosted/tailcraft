# Tailcraft for NeoForge

Play Minecraft with friends without opening a port on your router. Tailcraft gives your server or single-player world a `tc...` address that friends can paste into Minecraft. Nobody needs a separate Tailscale installation.

## Install

Put the same [Tailcraft JAR](https://github.com/Hellfrosted/tailcraft/releases/latest) in the host's and each player's `mods/` folder.

- Minecraft Java Edition 1.21.1
- [NeoForge](https://neoforged.net/) 21.1.266 or newer in the 21.1 series
- Windows, macOS, or Linux on x86-64 or ARM64

Tailcraft runs a small network helper bundled in the JAR. Some antivirus tools or managed hosts may block it.

## Join a world

Go to **Multiplayer**, choose **Add Server** or **Direct Connection**, and paste the full `tc...` address into **Server Address**.

## Share a single-player world

1. Pause the game and click **Open to LAN**.
2. Switch **Tailcraft** to **On**, then click **Start LAN World**.
3. Click **[Copy]** in chat and send the address to your friends. It stops working when you close the world.

## Run a dedicated server

Start the server and look for the `tc...` address in the console. You can also find it in `config/tailcraft.json`. The address stays the same across restarts, and the ordinary server port still works.

Anyone with the address can reach the server. Keep `online-mode=true` and enable the whitelist for a private game. Players who join through Tailcraft appear to connect from `127.0.0.1`, so ban by player name instead of IP.

Run these from the console or as a level 4 operator:

- `/tailcraft address` shows the current address.
- `/tailcraft regenerate confirm` replaces it. Players will need the new address.

`/tc` is shorthand for `/tailcraft`. To turn Tailcraft off, set `"enabled": false` in `config/tailcraft.json` and restart.

If you move the server, copy `config/tailcraft/server.key` with it to keep the same address. Keep that file private.

This is an unofficial NeoForge port of [RefinedChicken's Tailcraft](https://github.com/RefinedChicken/tailcraft), which started with Tailscale's [Tailcat for Minecraft](https://github.com/tailscale/tailcat-for-minecraft) prototype. [License](LICENSE)
