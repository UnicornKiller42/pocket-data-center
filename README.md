# Pocket Data Center

Turn the devices around you into a tiny data center. Open the page on a
laptop, scan the code with a phone, and the two split one big math job:
counting every prime number below ten billion.

## Try it

1. Open the page on a computer. It already works alone: press
   **START THE JOB** and watch the one-unit rack count.
2. To add a phone, scan the QR code with the phone's camera and open the
   link.
3. The phone shows a reply code. Hold it up to the computer's camera with
   **SCAN THE PHONE'S CODE**, or copy it on the phone and paste it on the
   computer, then press **CONNECT**.
4. Press **START THE JOB** on either device. Each device shows up as a
   unit in the ASCII rack with its share of the work, its speed and a
   progress bar. At the end the combined count is checked against the
   published answer, 455,052,511.

Two tabs on one computer work too: use **COPY INVITE LINK** and open it in
a second tab.

## How it works

- **The job** is cut into 1,000 chunks of 10 million numbers. Each device
  asks for a chunk, counts the primes in it with a segmented sieve, hands
  back the count and asks for the next one. A faster device comes back
  sooner, so it ends up doing more. If a device leaves, its unfinished
  chunks go back in the queue.
- **The math, the queue and the rack drawing** are written in Go and
  compiled to WebAssembly (`main.wasm`).
- **The link is direct** between the devices (WebRTC data channel). There
  is no server for the data and no sign-up. A free public STUN server
  (`stun.l.google.com`) only tells each device its own internet address.
- **Finding each other without a server:** the devices swap one code
  each. The invite (in the QR link, after `#join=`) and the reply hold only
  what changes between links: a login pair for the link, the fingerprint
  of its encryption key, and the addresses where the device can be
  reached. That keeps the codes around 100 to 200 characters. The full
  link description is rebuilt from them on the other side (`dc/signal.go`).

## Limits

- Both devices need a network path to each other. Most home and phone
  networks allow it; some strict company or hotel networks do not, and
  then the devices never link (there is no relay server).
- Scanning the reply code needs a camera on the computer. Without one,
  copy the code on the phone (or send it to yourself) and paste it.
- Each invite is good for one device. After a device joins, a fresh invite
  appears for the next one.

## Build and test

```sh
./build.sh      # GOOS=js GOARCH=wasm, refreshes main.wasm and wasm_exec.js
go test ./...
python3 -m http.server   # then open http://localhost:8000/
```

The built `main.wasm` and `wasm_exec.js` are committed, so the folder runs
from any static host with no build step.

## Credits

- QR codes are drawn with [qrcode-generator](https://github.com/kazuhikoarase/qrcode-generator)
  by Kazuhiko Arase (MIT), in `vendor/qrcode.js`.
- QR codes are read with [jsQR](https://github.com/cozmo/jsQR)
  (Apache 2.0, see `vendor/jsQR.LICENSE`), in `vendor/jsQR.js`.
- `wasm_exec.js` comes from the Go distribution (BSD style license).
