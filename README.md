# Pocket Data Center

Turn the devices around you into a tiny data center. Open the page on a
laptop, scan the code with a phone, and the two split one big job: count
primes, estimate pi, draw a fractal, hunt for a hash, or run a function
you wrote yourself.

## Try it

1. Open the page on a computer. Press **RUN WITH 2 WORKERS** to watch
   this computer split the job across two cores, or press **START THE
   JOB** to use only this tab. **+ ADD LOCAL WORKER** adds one more core.
2. To add a phone, scan the QR code with the phone's camera and open the
   link. **COPY PAIRING LINK**, beside the code, copies that same link
   for another tab or computer. **COPY PAIRING CODE** copies just the
   invite itself.
3. The phone shows a reply code. Hold it up to the computer's camera with
   **SCAN THE PHONE'S CODE**, or copy it on the phone and paste it on the
   computer, then press **CONNECT**.
4. Press **START THE JOB** on either device. The first device's job
   picker decides what runs. Each device shows up as a unit in the ASCII
   rack with its share of the work, its speed and a progress bar, and the
   total time is shown at the end.

Two tabs on one computer work too: use **COPY INVITE LINK** and open it in
a second tab.

## The jobs

| Job | What it does | Result |
| --- | --- | --- |
| Count primes | Counts the primes below 10 million, 100 million, 1 billion or 10 billion (the default). | The total, checked against the published count. |
| Estimate pi | Throws 100 million or 1 billion random darts at a square; the share inside the quarter circle gives pi. | The estimate next to the real pi. |
| Draw a fractal | Paints a 960 x 600 picture of the Mandelbrot set in 360 tiles of 40 x 40 dots. | The picture on the first device. Each tile is tinted and labelled (`U1`, `U2`...) by the device that painted it; a button switches the tint off. |
| Hash hunt | Tries `pocket-0`, `pocket-1`... until the SHA-256 of one starts with 4, 5 or 6 zeros. | The input and its hash. The hunt ends as soon as any device finds one. |
| Your own function | You write a JavaScript function `work(start, end)` that returns a number. The range you choose is split into at most 100 slices, handed out to the devices, and the answers are added up. | The sum. |

The prime count, the darts, the fractal tiles and the hash search are
written in Go and compiled to WebAssembly. Only your own function is
JavaScript.

### Running your own function

- The function runs in a Web Worker, away from the page, one slice at a
  time.
- A slice that runs longer than 10 seconds (for example an endless loop)
  stops the whole run with a message. So does an error, or an answer that
  is not a number.
- Another device never runs your code on its own. It shows the code and
  asks **Run this code from the other device?** first. If the answer is
  no, that device sits the run out and the others carry on.
- Only say yes to code from someone you trust. A Web Worker can use the
  device's processor and make network requests.

Example (it is prefilled): count the numbers whose digits add up to 10.

```js
function work(start, end) {
  let count = 0;
  for (let n = start; n < end; n++) {
    let sum = 0;
    for (let m = n; m > 0; m = Math.floor(m / 10)) sum += m % 10;
    if (sum === 10) count++;
  }
  return count;
}
```

## How it works

- **A job** is cut into chunks (the full prime run is 1,000 chunks of 10
  million numbers). Each device asks for a chunk, works on it, hands back
  the answer and asks for the next one. A faster device comes back
  sooner, so it ends up doing more. If a device leaves, its unfinished
  chunks go back in the queue.
- **Local workers** are extra cores in the same browser. Each one loads
  the same job runner and pulls chunks, so a laptop alone can show more
  than one unit. Each unit has its share and speed, and the bottom of
  the rack is the combined throughput. A phone joins that same rack
  through the QR code.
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
