# ROAD with 7 Days to Die (experimental)

This profile carries the documented default dedicated-server ports as direct TCP/UDP flows. It has not been tested in a 7 Days to Die game session, so keep its status experimental until a real client joins and plays successfully.

## Ports in the profile

The official server firewall guide lists TCP 26900 for the game-details query and UDP 26900, 26901, 26902, and 26903 for the server-list, Steam communication, game, and compatibility paths. It currently marks UDP 26903 unused but warns that omitting it can still block joining. The profile maps all five flows and leaves packet contents unchanged.

Official port reference: https://support.7daystodie.com/hc/en-us/articles/48451426400916-Opening-Ports-in-Firewall

## Host setup

1. Run the dedicated server on the same PC as the ROAD server engine.
2. Keep the ROAD plugin targets on 127.0.0.1 so ROAD forwards into the local game server.
3. Start ROAD in server mode with configs/server-7-days-to-die.json. For an internet-hosted WebSocket endpoint, use ROAD's Public Server Wizard and configure its generated address and authentication token on every ROAD client.
4. Do not expose the ROAD control port. The sample server config disables the control listener and binds the WebSocket origin to loopback for a local tunnel origin.

Keep LiteNetLib enabled in the dedicated server's `serverconfig.xml`. For the
direct-IP path used here, this setting disables SteamNetworking while leaving
LiteNetLib active:

```xml
<property name="ServerPort" value="26900" />
<property name="ServerDisabledNetworkProtocols" value="SteamNetworking" />
```

These are network settings only. Keep the existing server password, EAC, world,
and gameplay settings. Restart the game server only if its XML settings change.

If the game's web dashboard uses TCP 8080, choose a different ROAD WebSocket
origin port in the Public Server Wizard, for example 18080. The game's dashboard
and ROAD's WebSocket listener cannot bind the same address and port.

## Joining players

Each joining PC needs ROAD client mode with configs/client-7-days-to-die.json, the host's ROAD WebSocket address, and the ROAD token if authentication is enabled. The client opens local TCP and UDP listeners on 127.0.0.1. In 7 Days to Die, use direct connect to 127.0.0.1:26900 after those listeners are active.

The game server password is separate from the ROAD token. Keep both private and share them only with the intended players.

Use port **26900** in the game's direct-connect dialog. The game selects its
LiteNetLib port at base+2 (26902); do not enter 26902 as the base port. Preserve
all four UDP listeners and their port offsets when copying the client config.

Do not run this ROAD client preset on the dedicated server PC: its local 26900
and 26902 listeners conflict with the game server. A player on the host can join
the actual game server directly; remote players run ROAD client on their PCs.

## Build and validate

Both the host and joining players need current ROAD binaries, not just a new
`plugin.json`. Older binaries reject TCP plus `udp_listeners`. In those builds,
the Public Server Wizard can silently generate a default TCP-only client config
after the game template fails to load, losing the UDP gameplay routes.

The regular Windows package includes this profile alongside the other games:

```powershell
./scripts/build-windows.ps1
./build/windows/road-proxy.exe validate --server configs/server-7-days-to-die.json --client configs/client-7-days-to-die.json --plugins plugins
```

Open `build/windows/road-proxy.exe` on the host and each joining PC. Select
`7-days-to-die` in the Public Server Wizard and regenerate the public client
config. The ordinary client menu also applies the game's TCP/UDP template when
it discovers this profile on the server. The config must contain
`listen_network: "tcp"`, `listen_addr:
"127.0.0.1:26900"`, and **four** `udp_listeners`. Give the joining player the
matching generated config and updated client binary. The updated wizard stops
with a template error instead of producing an incomplete fallback.

For a local-only ROAD server test, run this from the new package directory:

```powershell
./road-server.exe -config configs/server-7-days-to-die.json
```

That preset binds ROAD to loopback. Remote players need the Public Server
Wizard's generated WebSocket address and token.

## Timeout checks

- If the log says `udp_listeners: only valid when listen_network is udp`, that
  PC is running an old ROAD binary. Update both ends.
- If the generated client config uses `25568` or has no UDP listeners, regenerate
  it with the updated wizard and the 7 Days to Die profile.
- The client log must show one TCP listener and UDP `server-list`, `steam-comms`,
  `game`, and `reserved` listeners before joining. TCP query success alone does
  not prove the UDP gameplay path works.
- With SteamNetworking disabled, an unused UDP 26901 listener is expected.
  UDP 26903 is also normally unused. Neither port must reply to every probe.
- `HTTP 401/403` or `websocket dial failed` points to the ROAD URL/token or
  transport. Use `wss://<host>/ws` for a public endpoint.
- UDP `game` metrics with transmitted packets but no received packets point to
  the game target, its bind address/firewall, or the game's protocol settings.
  Check that the dedicated server actually owns UDP 26902.
- If traffic flows in both directions but the game rejects the join, inspect
  the game client/server logs for version, password, authentication, EAC, or mod
  mismatches. Do not disable EAC just to hide an undiagnosed timeout.

## Limits and next verification

ROAD is a WebSocket-backed TCP/UDP tunnel, not a virtual LAN adapter. This profile does not carry LAN broadcast or Steam/EOS lobby, relay, or authentication traffic. Use direct IP connect; the Steam server list may not be usable through this path.

Next, verify one remote player can join, remain connected, and exchange gameplay traffic. If it fails, capture a short bounded packet-metadata trace and update the fixed-port map from observed server listeners. Do not add dynamic client source ports as fixed targets.

The automated `TestSevenDaysToDieTCPAndUDPTargets` test loads the real presets
and verifies TCP plus all four UDP routes against synthetic targets, including
TCP/UDP sharing one local port. This verifies ROAD routing, not game login or
an actual multiplayer session.
