# x10-keyboard

A small keyboard-first web UI for the eufy X10 Pro Omni. It proxies to the
`x10-ctl` HTTP API and needs only the Python standard library.

- Arrow keys / WASD drive the robot (manual remote mode).
- Space brakes and parks (lifts the mops).
- Single keys send commands: **H** dock, **C** auto clean, **P** pause, **R**
  resume, **Enter** stop, **G** go wash, **B** beep.

## Run

Start `x10-ctl` on the same machine (default `http://127.0.0.1:8351`), then:

```sh
BIND=0.0.0.0:8352 python3 x10-keyboard/server.py
```

Set `X10_CTL` if x10-ctl is elsewhere, e.g.
`X10_CTL=http://192.168.50.205:8351`. Open `http://<host>:8352`.

The page has no login, so anyone on the LAN can control the robot once it
reaches the port. Arrow driving needs a drive channel: either MQTT connected
(or x10-ctl running on the robot). Without it `/api/move` replies
`no channel available`.