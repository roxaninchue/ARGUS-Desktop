// browser_swipe's page script (pure_browser_gestures.go, browserSwipeJS), run in jsdom (Finn, 2026-12-12).
// The script is read from the Go source, so this checks the code that ships: it parses, a carousel that listens
// to pointer or touch events moves (how "gesture"), a box that only scrolls is scrolled the right way (how
// "scroll"), the page is scrolled when nothing else is, a missing element is reported, and the events go in the
// finger's direction.
const fs = require('fs');
const path = require('path');
const { JSDOM } = require('jsdom');

const src = fs.readFileSync(path.join(__dirname, '..', 'pure_browser_gestures.go'), 'utf8');
const m = src.match(/const browserSwipeJS = `([\s\S]*?)`/);
if (!m) { console.error('FAIL: browserSwipeJS not found'); process.exit(1); }
const tmpl = m[1];
const script = (dir, ref, dist) => tmpl.replace('%q', JSON.stringify(dir)).replace('%d', String(ref)).replace('%g', String(dist));

let failures = 0;
const ok = (cond, what) => { if (cond) { console.log('ok   ' + what); } else { failures++; console.error('FAIL ' + what); } };

function page(html) {
  const dom = new JSDOM('<!doctype html><body>' + html + '</body>', { runScripts: 'outside-only', pretendToBeVisual: true });
  const w = dom.window;
  Object.defineProperty(w, 'innerWidth', { value: 800 });
  Object.defineProperty(w, 'innerHeight', { value: 600 });
  return w;
}
const run = (w, dir, ref, dist) => w.eval(script(dir, ref, dist));
// jsdom has no layout: give an element the box a browser would.
const box = (el, left, top, width, height) => { el.getBoundingClientRect = () => ({ left, top, width, height, right: left + width, bottom: top + height }); };

// 1. It parses and runs for each direction on an empty page.
for (const d of ['up', 'down', 'left', 'right']) {
  const w = page('<p>hi</p>');
  let r;
  try { r = run(w, d, 0, 0.6); } catch (e) { r = { err: String(e) }; }
  ok(r && r.ok === true && ['gesture', 'scroll', 'none'].includes(r.how), 'runs: swipe ' + d + ' → ' + JSON.stringify(r));
}

// 2. A carousel driven by pointer events: a left swipe shows the next slide (the page's own handler).
{
  const w = page('<div id="c" data-argus-ref="5"><span id="s">slide 1</span></div>');
  const c = w.document.getElementById('c');
  box(c, 100, 100, 400, 200);
  let x0 = null, n = 1;
  c.addEventListener('pointerdown', e => { x0 = e.clientX; });
  c.addEventListener('pointerup', e => { if (x0 !== null && e.clientX < x0 - 10) { n++; w.document.getElementById('s').textContent = 'slide ' + n; } x0 = null; });
  const r = run(w, 'left', 5, 0.6);
  ok(r.ok && r.how === 'gesture' && w.document.getElementById('s').textContent === 'slide 2', 'pointer carousel moves on a left swipe: ' + JSON.stringify(r));
}

// 3. The finger's direction: right swipe moves the pointer right, up moves it up.
{
  const w = page('<div id="c" data-argus-ref="3">x</div>');
  const c = w.document.getElementById('c');
  box(c, 100, 100, 400, 200);
  const seen = [];
  c.addEventListener('pointermove', e => seen.push([e.clientX, e.clientY]));
  run(w, 'right', 3, 0.5);
  ok(seen.length === 8 && seen[7][0] - seen[0][0] > 150 && seen[7][1] === seen[0][1] && seen[0][0] >= 100 && seen[7][0] <= 500, 'a right swipe moves right, within the element: ' + JSON.stringify([seen[0], seen[7]]));
  seen.length = 0;
  run(w, 'up', 3, 0.5);
  ok(seen.length === 8 && seen[7][1] < seen[0][1] && seen[7][0] === seen[0][0], 'an up swipe moves up');
}

// 4. A box that scrolls sideways and has no handlers: a left swipe scrolls it toward its end (scrollLeft grows).
{
  const w = page('<div id="b" style="overflow-x:auto"><div id="i" data-argus-ref="7">wide</div></div>');
  const b = w.document.getElementById('b');
  Object.defineProperty(b, 'scrollWidth', { value: 3000 });
  Object.defineProperty(b, 'clientWidth', { value: 800 });
  let left = 0;
  Object.defineProperty(b, 'scrollLeft', { get: () => left, set: v => { left = v; } });
  b.scrollBy = o => { left += o.left || 0; };
  const r = run(w, 'left', 7, 0.5);
  ok(r.ok && r.how === 'scroll' && r.box === true && left > 0, 'a sideways box scrolls forward on a left swipe: ' + JSON.stringify(r) + ' left=' + left);
}

// 5. Nothing scrolls on the element's axis: the page itself is scrolled (an up swipe scrolls down).
{
  const w = page('<p data-argus-ref="2">text</p>');
  let calls = [];
  w.scrollBy = o => { calls.push(o); };
  run(w, 'up', 2, 0.5);
  ok(calls.length === 1 && calls[0].top > 0 && (calls[0].left || 0) === 0, 'an up swipe scrolls the page down: ' + JSON.stringify(calls));
  calls = [];
  run(w, 'down', 0, 0.5);
  ok(calls.length === 1 && calls[0].top < 0, 'a down swipe scrolls the page up');
}

// 5b. A swipe at the screen's edge stays on the screen.
{
  const w = page('<div id="e" data-argus-ref="8">edge</div>');
  const e = w.document.getElementById('e');
  box(e, -300, 50, 400, 100);
  const xs = [];
  e.addEventListener('pointermove', ev => xs.push(ev.clientX));
  e.addEventListener('pointerdown', ev => xs.push(ev.clientX));
  run(w, 'right', 8, 1);
  ok(xs.length === 9 && xs.every(x => x >= 1 && x <= 799), 'the path stays on the screen: ' + JSON.stringify([xs[0], xs[8]]));
}

// 6. A missing element is reported, not swiped.
{
  const w = page('<p>x</p>');
  const r = run(w, 'left', 99, 0.6);
  ok(r.ok === false && /no element \[99\]/.test(r.why), 'missing element: ' + JSON.stringify(r));
}

// 7. Touch events reach handlers where the engine has Touch (jsdom may not: then only pointer and mouse go).
{
  const w = page('<div id="c" data-argus-ref="4">x</div>');
  const c = w.document.getElementById('c');
  const types = new Set();
  for (const t of ['pointerdown', 'pointermove', 'pointerup', 'mousedown', 'mousemove', 'mouseup', 'touchstart', 'touchmove', 'touchend']) {
    c.addEventListener(t, () => types.add(t));
  }
  run(w, 'left', 4, 0.6);
  const need = ['pointerdown', 'pointermove', 'pointerup', 'mousedown', 'mousemove', 'mouseup'];
  ok(need.every(t => types.has(t)), 'pointer and mouse events sent: ' + [...types].join(','));
  if (typeof w.Touch === 'function') ok(types.has('touchstart') && types.has('touchend'), 'touch events sent');
}

if (failures) { console.error(failures + ' failure(s)'); process.exit(1); }
console.log('all swipe checks passed');
