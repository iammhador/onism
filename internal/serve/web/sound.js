// Plays a computer's sound as it arrives (an AudioWorklet, see screen.js).
// A little is kept in hand so a slow moment on the network isn't heard; when
// too much has piled up the oldest is dropped, so sound stays with the picture.
class OnismSound extends AudioWorkletProcessor {
  constructor() {
    super();
    this.q = []; this.at = 0; this.have = 0; this.on = false;
    this.want = this.base = 0.12 * sampleRate; // grows when it runs dry, up to half a second
    this.low = Infinity; this.calm = 0; // the least in hand lately, and for how long
    this.port.onmessage = (e) => {
      this.q.push(e.data); this.have += e.data[0].length;
      if (this.have > this.want + 0.35 * sampleRate) this.trim(this.want);
    };
  }
  trim(to) { while (this.q.length > 1 && this.have > to) { this.have -= this.q[0][0].length - this.at; this.at = 0; this.q.shift(); } }
  // Ten seconds without running dry: less is enough, and what was never
  // needed goes, so the delay of a bad moment doesn't stay.
  settle(n) {
    this.low = Math.min(this.low, this.have);
    if ((this.calm += n) < 10 * sampleRate) return;
    this.want = Math.max(this.base, this.want * 0.85);
    const over = this.low - this.want;
    if (over > 0.04 * sampleRate) this.trim(this.have - over);
    this.low = Infinity; this.calm = 0;
  }
  process(_, outs) {
    const [l, r] = outs[0], n = l.length;
    if (!this.on && this.have < this.want) return true;
    this.on = true;
    for (let i = 0; i < n;) {
      const c = this.q[0];
      if (!c) { this.on = false; this.want = Math.min(this.want * 1.4, 0.5 * sampleRate); this.low = Infinity; this.calm = 0; break; }
      const k = Math.min(n - i, c[0].length - this.at);
      l.set(c[0].subarray(this.at, this.at + k), i);
      if (r) r.set(c[1].subarray(this.at, this.at + k), i);
      i += k; this.at += k; this.have -= k;
      if (this.at >= c[0].length) { this.q.shift(); this.at = 0; }
    }
    if (this.on) this.settle(n);
    return true;
  }
}
registerProcessor("onism-sound", OnismSound);
