// airs drawing helpers: stroke capture, smoothing, what a drawing marks, and
// the image an agent reads. Pure helpers with no page state; app.js wires them
// into notes. All coordinates are page coordinates (CSS px, scroll included)
// unless a function says otherwise.
(function () {
  "use strict";

  var RED = "#d93025";
  var TEXT = "#333";

  function inkWidth(p) { return 1.5 + 2.5 * (p == null ? 0.5 : p); }

  function pageRect(el) {
    var r = el.getBoundingClientRect();
    return { left: r.left + window.scrollX, top: r.top + window.scrollY, right: r.right + window.scrollX,
      bottom: r.bottom + window.scrollY, width: r.width, height: r.height };
  }

  function bbox(points) {
    var b = { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity };
    for (var i = 0; i < points.length; i++) {
      var p = points[i];
      if (p[0] < b.left) b.left = p[0];
      if (p[0] > b.right) b.right = p[0];
      if (p[1] < b.top) b.top = p[1];
      if (p[1] > b.bottom) b.bottom = p[1];
    }
    return b;
  }

  // A stroke whose ends meet (within a quarter of its size) is a lasso.
  function isClosed(points) {
    if (points.length < 8) return false;
    var b = bbox(points);
    var diag = Math.hypot(b.right - b.left, b.bottom - b.top);
    if (diag < 12) return false;
    var a = points[0], z = points[points.length - 1];
    return Math.hypot(z[0] - a[0], z[1] - a[1]) <= 0.25 * diag;
  }

  function pointInPolygon(x, y, points) {
    var inside = false;
    for (var i = 0, j = points.length - 1; i < points.length; j = i++) {
      var xi = points[i][0], yi = points[i][1], xj = points[j][0], yj = points[j][1];
      if ((yi > y) !== (yj > y) && x < (xj - xi) * (y - yi) / (yj - yi) + xi) inside = !inside;
    }
    return inside;
  }

  // The words of block in document order, each with its page rect and font.
  function wordBoxes(block, skip) {
    var out = [];
    var walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
    var range = document.createRange();
    for (var node = walker.nextNode(); node; node = walker.nextNode()) {
      var parent = node.parentElement;
      if (!parent || (skip && parent.closest(skip))) continue;
      var style = window.getComputedStyle(parent);
      var font = style.font || (style.fontStyle + " " + style.fontWeight + " " + style.fontSize + " " + style.fontFamily);
      var re = /\S+/g, m;
      while ((m = re.exec(node.data))) {
        range.setStart(node, m.index);
        range.setEnd(node, m.index + m[0].length);
        var r = range.getBoundingClientRect();
        if (!r.width && !r.height) continue;
        out.push({ text: m[0], font: font, rect: { left: r.left + window.scrollX, top: r.top + window.scrollY,
          right: r.right + window.scrollX, bottom: r.bottom + window.scrollY, width: r.width, height: r.height } });
      }
    }
    return out;
  }

  function segmentHitsRect(a, b, r) {
    var steps = Math.max(1, Math.ceil(Math.hypot(b[0] - a[0], b[1] - a[1]) / 2));
    for (var i = 0; i <= steps; i++) {
      var x = a[0] + (b[0] - a[0]) * i / steps, y = a[1] + (b[1] - a[1]) * i / steps;
      if (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return true;
    }
    return false;
  }

  function truncBytes(s, max) {
    var enc = new TextEncoder();
    if (enc.encode(s).length <= max) return s;
    var cps = Array.from(s);
    while (cps.length && enc.encode(cps.join("") + "…").length > max) cps.pop();
    return cps.join("") + "…";
  }

  // The words a drawing marks: those a stroke passes through (padded by 4px);
  // for a lasso, only the words whose centre it encloses. Runs of marked words are joined by spaces, gaps
  // by " … ".
  function markedQuote(words, strokes, maxBytes) {
    var marked = words.map(function () { return false; });
    var PAD = 4;
    strokes.forEach(function (s) {
      var pts = s.points;
      var closed = isClosed(pts);
      words.forEach(function (w, i) {
        if (marked[i]) return;
        var r = { left: w.rect.left - PAD, top: w.rect.top - PAD, right: w.rect.right + PAD, bottom: w.rect.bottom + PAD };
        // A lasso marks what it encloses, not the neighbours its line brushes past.
        if (closed) {
          marked[i] = pointInPolygon((w.rect.left + w.rect.right) / 2, (w.rect.top + w.rect.bottom) / 2, pts);
          return;
        }
        if (pts.length === 1) { marked[i] = segmentHitsRect(pts[0], pts[0], r); return; }
        for (var k = 1; k < pts.length; k++) {
          if (segmentHitsRect(pts[k - 1], pts[k], r)) { marked[i] = true; return; }
        }
      });
    });
    var parts = [], run = [];
    for (var i = 0; i < words.length; i++) {
      if (marked[i]) run.push(words[i].text);
      else if (run.length) { parts.push(run.join(" ")); run = []; }
    }
    if (run.length) parts.push(run.join(" "));
    return truncBytes(parts.join(" … "), maxBytes);
  }

  function r1(v) { return Math.round(v * 10) / 10; }

  // An SVG path through points (block-relative [x, y, p]) with midpoint
  // quadratic smoothing, scaled by scale.
  function pathD(points, scale) {
    if (!points.length) return "";
    var s = scale || 1;
    var P = function (p) { return r1(p[0] * s) + " " + r1(p[1] * s); };
    if (points.length === 1) return "M" + P(points[0]) + "l0.01 0";
    var d = "M" + P(points[0]);
    for (var i = 1; i < points.length - 1; i++) {
      var a = points[i], b = points[i + 1];
      d += "Q" + P(a) + " " + P([(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]);
    }
    return d + "L" + P(points[points.length - 1]);
  }

  // Draw one stroke onto ctx, offset by (ox, oy); width follows pressure.
  function drawStroke(ctx, points, ox, oy) {
    ctx.strokeStyle = RED;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    if (points.length === 1) {
      var q = points[0];
      ctx.fillStyle = RED;
      ctx.beginPath();
      ctx.arc(q[0] - ox, q[1] - oy, inkWidth(q[2]) / 2, 0, 2 * Math.PI);
      ctx.fill();
      return;
    }
    var prev = [points[0][0] - ox, points[0][1] - oy];
    for (var i = 1; i < points.length; i++) {
      var a = points[i], b = points[i + 1];
      var end = b ? [(a[0] + b[0]) / 2 - ox, (a[1] + b[1]) / 2 - oy] : [a[0] - ox, a[1] - oy];
      ctx.lineWidth = inkWidth(a[2]);
      ctx.beginPath();
      ctx.moveTo(prev[0], prev[1]);
      ctx.quadraticCurveTo(a[0] - ox, a[1] - oy, end[0], end[1]);
      ctx.stroke();
      prev = end;
    }
  }

  function toBlob(canvas) {
    return new Promise(function (resolve, reject) {
      try {
        canvas.toBlob(function (b) { b ? resolve(b) : reject(new Error("no image")); }, "image/png");
      } catch (e) { reject(e); }
    });
  }

  // The image an agent reads: the touched blocks' text and pictures with the
  // strokes in red, on white. Redrawn smaller while over opts.maxBytes.
  function snapshot(blocks, strokes, opts) {
    opts = opts || {};
    var maxWidth = opts.maxWidth || 2000, maxBytes = opts.maxBytes || 1.5e6;
    var area = { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity };
    function grow(r) {
      area.left = Math.min(area.left, r.left); area.top = Math.min(area.top, r.top);
      area.right = Math.max(area.right, r.right); area.bottom = Math.max(area.bottom, r.bottom);
    }
    blocks.forEach(function (b) { grow(pageRect(b)); });
    strokes.forEach(function (s) { grow(bbox(s.points)); });
    var PAD = 16;
    area.left -= PAD; area.top -= PAD; area.right += PAD; area.bottom += PAD;
    var w = area.right - area.left, h = area.bottom - area.top;
    var words = [], imgs = [];
    blocks.forEach(function (b) {
      words = words.concat(wordBoxes(b, opts.skip));
      var list = b.tagName === "IMG" ? [b] : Array.prototype.slice.call(b.querySelectorAll("img"));
      list.forEach(function (im) { if (!opts.skip || !im.closest(opts.skip)) imgs.push(im); });
    });

    function draw(scale, withImages) {
      var c = document.createElement("canvas");
      c.width = Math.max(1, Math.ceil(w * scale));
      c.height = Math.max(1, Math.ceil(h * scale));
      var ctx = c.getContext("2d");
      ctx.fillStyle = "#fff";
      ctx.fillRect(0, 0, c.width, c.height);
      ctx.scale(scale, scale);
      if (withImages) {
        imgs.forEach(function (im) {
          if (!im.complete || !im.naturalWidth) return;
          var r = pageRect(im);
          try { ctx.drawImage(im, r.left - area.left, r.top - area.top, r.width, r.height); } catch (e) {}
        });
      }
      ctx.fillStyle = TEXT;
      ctx.textBaseline = "middle";
      words.forEach(function (wd) {
        ctx.font = wd.font;
        ctx.fillText(wd.text, wd.rect.left - area.left, (wd.rect.top + wd.rect.bottom) / 2 - area.top);
      });
      strokes.forEach(function (s) { drawStroke(ctx, s.points, area.left, area.top); });
      return toBlob(c);
    }

    function attempt(scale, withImages) {
      return draw(scale, withImages).then(function (blob) {
        if (blob.size > maxBytes && scale > 0.4) return attempt(scale * 0.7, withImages);
        return blob;
      }, function (err) {
        if (withImages) return attempt(scale, false); // a picture tainted the canvas
        throw err;
      });
    }
    var scale = Math.min(2, maxWidth / w, 4096 / h);
    return attempt(scale, true);
  }

  // Recorder captures strokes drawn anywhere on the page. Its two canvases
  // cover only the viewport (WebKit refuses page-sized canvases) and redraw
  // on scroll; strokes are kept in page coordinates. Once a pen has drawn,
  // touch scrolls instead of drawing, so hands keep reading while the pen writes.
  function Recorder() {
    function layer(z) {
      var c = document.createElement("canvas");
      c.className = "airs-ink-canvas";
      c.style.zIndex = z;
      document.body.appendChild(c);
      return { el: c, ctx: c.getContext("2d") };
    }
    var dry = layer(3), wet = layer(4);
    var strokes = [], cur = null, penSeen = false, scrollY = null, frame = 0, predicted = [];
    var vw = 0, vh = 0;

    function size() {
      var dpr = Math.min(window.devicePixelRatio || 1, 3);
      vw = window.innerWidth;
      vh = window.innerHeight;
      [dry, wet].forEach(function (l) {
        l.el.width = Math.ceil(vw * dpr);
        l.el.height = Math.ceil(vh * dpr);
        l.ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      });
      redrawDry();
      paintWet();
    }
    function pt(e) {
      var p = e.pointerType === "mouse" || !e.pressure ? 0.5 : Math.min(1, e.pressure);
      // client + scroll, like every other rect here (pageX isn't set on every synthesized event)
      return [r1(e.clientX + window.scrollX), r1(e.clientY + window.scrollY), Math.round(p * 100) / 100];
    }
    function redrawDry() {
      dry.ctx.clearRect(0, 0, vw, vh);
      strokes.forEach(function (s) { drawStroke(dry.ctx, s.points, window.scrollX, window.scrollY); });
    }
    function paintWet() {
      frame = 0;
      wet.ctx.clearRect(0, 0, vw, vh);
      if (cur) drawStroke(wet.ctx, cur.points.concat(predicted), window.scrollX, window.scrollY);
    }
    function schedule() { if (!frame) frame = requestAnimationFrame(paintWet); }
    var scrollFrame = 0;
    function onScroll() {
      if (scrollFrame) return;
      scrollFrame = requestAnimationFrame(function () { scrollFrame = 0; redrawDry(); paintWet(); });
    }

    function down(e) {
      if (e.pointerType === "pen") penSeen = true;
      e.preventDefault();
      if (penSeen && e.pointerType === "touch") { scrollY = e.clientY; return; }
      if (cur) return; // one stroke at a time
      try { wet.el.setPointerCapture(e.pointerId); } catch (err) {}
      cur = { id: e.pointerId, points: [pt(e)] };
      schedule();
    }
    function move(e) {
      if (scrollY != null && e.pointerType === "touch") {
        window.scrollBy(0, scrollY - e.clientY);
        scrollY = e.clientY;
        return;
      }
      if (!cur || e.pointerId !== cur.id) return;
      var evs = e.getCoalescedEvents ? e.getCoalescedEvents() : [];
      if (!evs.length) evs = [e];
      evs.forEach(function (ce) { cur.points.push(pt(ce)); });
      predicted = e.getPredictedEvents ? e.getPredictedEvents().map(pt) : [];
      schedule();
    }
    function up(e) {
      if (e.pointerType === "touch" && scrollY != null) { scrollY = null; return; }
      if (!cur || e.pointerId !== cur.id) return;
      if (e.type === "pointerup") cur.points.push(pt(e));
      strokes.push({ points: cur.points });
      cur = null;
      predicted = [];
      drawStroke(dry.ctx, strokes[strokes.length - 1].points, window.scrollX, window.scrollY);
      schedule();
    }
    wet.el.addEventListener("pointerdown", down);
    wet.el.addEventListener("pointermove", move);
    wet.el.addEventListener("pointerup", up);
    wet.el.addEventListener("pointercancel", up);
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", size);
    size();

    return {
      strokes: function () { return strokes.slice(); },
      undo: function () { strokes.pop(); redrawDry(); },
      clear: function () { strokes = []; redrawDry(); },
      penSeen: function () { return penSeen; },
      destroy: function () {
        if (frame) cancelAnimationFrame(frame);
        if (scrollFrame) cancelAnimationFrame(scrollFrame);
        window.removeEventListener("scroll", onScroll);
        window.removeEventListener("resize", size);
        [dry, wet].forEach(function (l) { l.el.width = 0; l.el.height = 0; l.el.remove(); }); // free canvas memory now
      },
    };
  }

  window.airsInk = {
    isClosed: isClosed,
    pointInPolygon: pointInPolygon,
    wordBoxes: wordBoxes,
    markedQuote: markedQuote,
    pathD: pathD,
    pageRect: pageRect,
    inkWidth: inkWidth,
    snapshot: snapshot,
    Recorder: Recorder,
  };
})();
