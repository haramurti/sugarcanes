document.querySelectorAll('form[data-confirm]').forEach(function (f) {
  f.addEventListener('submit', function (e) { if (!confirm(f.dataset.confirm)) e.preventDefault(); });
});
document.querySelectorAll('form').forEach(function (f) {
  f.addEventListener("submit", function (e) { if (e.defaultPrevented) return;
    var b = f.querySelector('button[type=submit]');
    if (b) setTimeout(function () { b.disabled = true; }, 0);
  });
});

// Now-playing style player for the letter's song.
document.querySelectorAll('[data-player]').forEach(function (p) {
  var a = p.querySelector('audio'), scrub = p.querySelector('.scrub');
  var cur = p.querySelector('[data-cur]'), dur = p.querySelector('[data-dur]');
  var toggle = p.querySelector('[data-act=toggle]'), loop = p.querySelector('[data-act=loop]');
  var fmt = function (t) { if (!isFinite(t)) return '–:––'; t = Math.floor(t); return Math.floor(t / 60) + ':' + ('0' + t % 60).slice(-2); };
  var paint = function () { scrub.style.setProperty('--p', (scrub.value / 10) + '%'); };
  var seek = function (t) { a.currentTime = Math.max(0, Math.min(a.duration || 0, t)); };
  p.addEventListener('click', function (e) {
    var b = e.target.closest('[data-act]'); if (!b) return;
    switch (b.dataset.act) {
      case 'toggle': a.paused ? a.play() : a.pause(); break;
      case 'restart': seek(0); break;
      case 'back': seek(a.currentTime - 10); break;
      case 'fwd': seek(a.currentTime + 10); break;
      case 'loop': a.loop = !a.loop; b.setAttribute('aria-pressed', a.loop); break;
    }
  });
  a.addEventListener('play', function () { p.classList.add('playing'); toggle.setAttribute('aria-label', 'Pause'); });
  a.addEventListener('pause', function () { p.classList.remove('playing'); toggle.setAttribute('aria-label', 'Play'); });
  // Some servers don't report a length up front; nudge the browser to compute it.
  var probing = false;
  a.addEventListener('loadedmetadata', function () {
    if (a.duration === Infinity) { probing = true; a.currentTime = 1e9; }
    dur.textContent = fmt(a.duration);
  });
  a.addEventListener('durationchange', function () {
    if (isFinite(a.duration)) {
      dur.textContent = fmt(a.duration);
      if (probing) { probing = false; a.currentTime = 0; }
    }
  });
  a.addEventListener('timeupdate', function () {
    cur.textContent = fmt(a.currentTime);
    if (a.duration && !scrub.matches(':active')) { scrub.value = Math.round(a.currentTime / a.duration * 1000); paint(); }
  });
  scrub.addEventListener('input', function () { if (a.duration) a.currentTime = scrub.value / 1000 * a.duration; paint(); });
});

// Mini "now playing" bar that stays on top while reading; it hides once the
// full player at the end of the letter is on screen.
(function () {
  var mini = document.querySelector('[data-mini]');
  var a = document.querySelector('[data-player] audio');
  if (!mini || !a) return;
  var btn = mini.querySelector('[data-mini-toggle]'), bar = mini.querySelector('[data-mini-bar]');
  btn.addEventListener('click', function () { a.paused ? a.play() : a.pause(); });
  a.addEventListener('play', function () { mini.classList.add('playing'); btn.setAttribute('aria-label', 'Pause'); });
  a.addEventListener('pause', function () { mini.classList.remove('playing'); btn.setAttribute('aria-label', 'Play'); });
  a.addEventListener('timeupdate', function () {
    if (a.duration && isFinite(a.duration)) bar.style.width = (a.currentTime / a.duration * 100) + '%';
  });
  var full = document.querySelector('.song');
  if (full && 'IntersectionObserver' in window) {
    new IntersectionObserver(function (es) {
      mini.classList.toggle('away', es[0].isIntersecting);
    }, { threshold: 0.25 }).observe(full);
  }
})();

// Wrapped-style story intro shown each time a letter opens.
(function () {
  var w = document.querySelector('[data-wrapped]');
  var replay = document.querySelector('[data-replay]');
  if (!w) { if (replay) replay.hidden = true; return; }
  var slides = [].slice.call(w.querySelectorAll('.w-slide'));
  var bars = w.querySelector('.w-bars'), hint = w.querySelector('.w-hint');
  var audio = document.querySelector('[data-player] audio');
  var LEN = 4200, idx = -1, start = 0, held = 0, raf = 0, paused = false, waiting = false, timer = 0;
  slides.forEach(function () { bars.appendChild(document.createElement('span')); });
  var barEls = [].slice.call(bars.children);

  function show(i) {
    if (i >= slides.length) return close();
    if (i < 0) i = 0;
    slides.forEach(function (s, j) { s.classList.toggle('on', j === i); s.classList.toggle('past', j < i); });
    barEls.forEach(function (b, j) { b.style.setProperty('--fill', j < i ? '100%' : '0%'); });
    idx = i; start = performance.now(); held = 0;
    waiting = !!slides[i].querySelector('[data-snap]:not(.shown)');
    w.classList.toggle('light', slides[i].hasAttribute('data-light'));
    if (slides[i].hasAttribute('data-song-slide') && audio && audio.paused) {
      var p = audio.play(); if (p && p.catch) p.catch(function () {});
    }
  }
  function tick(now) {
    if (!paused && !waiting) {
      var t = Math.min(1, (now - start - held) / (+slides[idx].dataset.len || LEN));
      if (barEls[idx]) barEls[idx].style.setProperty('--fill', (t * 100) + '%');
      if (t >= 1 && !slides[idx].querySelector('.w-open')) show(idx + 1);
    }
    raf = requestAnimationFrame(tick);
  }
  // A slide with a covered photo waits: the first tap uncovers it, the next one moves on.
  function next() {
    var snap = waiting && slides[idx].querySelector('[data-snap]');
    if (!snap) return show(idx + 1);
    snap.classList.add('shown'); waiting = false; start = performance.now(); held = 0;
  }
  // The envelope opens, the letter slides out and fills the screen, then the page shows.
  function unseal() {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return close();
    cancelAnimationFrame(raf);
    w.classList.add('unsealing');
    timer = setTimeout(close, 3300);
  }
  function open() {
    [].forEach.call(w.querySelectorAll('[data-snap]'), function (s) { s.classList.remove('shown'); });
    document.body.classList.add('w-lock');
    clearTimeout(timer); w.classList.remove('closing', 'unsealing'); w.classList.add('open');
    show(0); cancelAnimationFrame(raf); raf = requestAnimationFrame(tick);
    w.querySelector('.w-skip').focus({ preventScroll: true });
  }
  function close() {
    if (w.classList.contains('closing')) return;
    cancelAnimationFrame(raf); clearTimeout(timer);
    w.classList.add('closing');
    timer = setTimeout(function () { w.classList.remove('open', 'closing', 'unsealing'); document.body.classList.remove('w-lock'); }, 550);
    window.scrollTo({ top: 0, behavior: 'instant' });
  }

  var pauseAt = 0;
  w.addEventListener('pointerdown', function () { paused = true; pauseAt = performance.now(); });
  w.addEventListener('pointerup', function () { if (paused) { held += performance.now() - pauseAt; paused = false; } });
  w.addEventListener('click', function (e) {
    if (e.target.closest('[data-skip]')) { e.stopPropagation(); return close(); }
    if (w.classList.contains('unsealing')) return close();
    if (e.target.closest('[data-unseal]')) return unseal();
    hint.classList.add('gone');
    var x = e.clientX / window.innerWidth;
    // first tap anywhere counts as a gesture, so the song can start on its slide
    if (e.detail && x < 0.3 && !(waiting && e.target.closest('[data-snap]'))) show(idx - 1); else next();
  });
  document.addEventListener('keydown', function (e) {
    if (!w.classList.contains('open') || w.classList.contains('closing')) return;
    if (e.key === 'Escape') close();
    else if (w.classList.contains('unsealing')) return;
    else if (e.key === ' ' && e.target.closest('[data-unseal], .w-skip')) return;
    else if (e.key === 'ArrowRight' || e.key === ' ') { e.preventDefault(); next(); }
    else if (e.key === 'ArrowLeft') show(idx - 1);
  });
  if (replay) replay.addEventListener('click', open);
  open();
})();

// Photo strip: each frame stays blank until it is tapped.
[].forEach.call(document.querySelectorAll('.strip [data-snap]'), function (b) {
  b.addEventListener('click', function () { b.classList.add('shown'); b.setAttribute('aria-label', 'Photo'); });
});

// Opening "Write back" glides the form into view.
(function () {
  var d = document.querySelector('.reply-toggle');
  if (d) d.addEventListener('toggle', function () {
    if (d.open) d.scrollIntoView({ block: 'center' }); // smooth via CSS
  });
})();

// Tint the song, character and weather slides with the main color of their picture.
[].forEach.call(document.querySelectorAll('[data-tint]'), function (img) {
  // Loaded separately with CORS so the pixels are readable; if that fails the slide stays dark.
  var copy = new Image();
  copy.crossOrigin = 'anonymous';
  copy.onload = function () {
    var n = 32, c = document.createElement('canvas'), px;
    c.width = c.height = n;
    var g = c.getContext('2d');
    g.drawImage(copy, 0, 0, n, n);
    try { px = g.getImageData(0, 0, n, n).data; } catch (e) { return; }
    var hues = [], grey = 0;
    for (var i = 0; i < px.length; i += 4) {
      var r = px[i] / 255, gr = px[i + 1] / 255, b = px[i + 2] / 255;
      var hi = Math.max(r, gr, b), lo = Math.min(r, gr, b), d = hi - lo;
      if (d < 0.12) grey++; // nearly colorless, but may still hint at a tone
      if (d < 0.03) continue;
      var h = hi === r ? (gr - b) / d : hi === gr ? 2 + (b - r) / d : 4 + (r - gr) / d;
      h = (h * 60 + 360) % 360;
      var k = Math.floor(h / 24), bin = hues[k] || (hues[k] = { w: 0, r: 0, g: 0, b: 0 });
      bin.w += d; bin.r += r * d; bin.g += gr * d; bin.b += b * d; // vivid pixels count more
    }
    var top = hues.reduce(function (a, x) { return x && (!a || x.w > a.w) ? x : a; }, null);
    var rgb = top ? [top.r / top.w, top.g / top.w, top.b / top.w] : [0.5, 0.48, 0.5];
    // Make the color clear enough to notice; black-and-white covers stay muted.
    var want = !top ? 0 : grey > n * n * 0.85 ? 0.35 : 0.65;
    var max = Math.max.apply(null, rgb), min = Math.min.apply(null, rgb), sat = (max - min) / max;
    if (sat > 0 && sat < want) rgb = rgb.map(function (v) { return max - (max - v) * want / sat; });
    // Then set one brightness for every cover: visible on black, with white text readable on it.
    var lum = rgb.reduce(function (a, v, k) { return a + [0.2126, 0.7152, 0.0722][k] * Math.pow(v, 2.2); }, 0);
    var f = Math.pow(0.12 / lum, 1 / 2.2);
    rgb = rgb.map(function (v) { return Math.min(1, v * f); });
    var slide = img.closest('.w-slide');
    slide.style.setProperty('--tint-song', 'rgb(' + rgb.map(function (v) { return Math.round(v * 255); }).join(',') + ')');
    slide.classList.add('tinted');
  };
  copy.src = img.getAttribute('src') + '?tint=1';
});

// Admin: drop a song on a friend's row, or on the song box of their letter.
// The file goes straight to storage, so it isn't held to Vercel's upload limit.
(function () {
  var zones = document.querySelectorAll('[data-song-drop]');
  if (!zones.length) return;
  var hasFiles = function (e) { return e.dataTransfer && Array.prototype.indexOf.call(e.dataTransfer.types, 'Files') >= 0; };
  var busy = 0;
  // A near miss shouldn't make the browser leave the page to play the file.
  ['dragover', 'drop'].forEach(function (t) {
    window.addEventListener(t, function (e) { if (hasFiles(e) && !e.target.closest('input[type=file]')) e.preventDefault(); });
  });
  window.addEventListener('beforeunload', function (e) { if (busy) e.preventDefault(); });

  var post = function (url, body) {
    return fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
      .then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (j) {
          if (!r.ok || r.redirected) throw new Error(j.error || 'That didn’t work. Reload the page and try again.');
          return j;
        });
      });
  };
  var send = function (url, type, file, onProgress) {
    return new Promise(function (ok, no) {
      var x = new XMLHttpRequest();
      x.open('PUT', url);
      x.setRequestHeader('Content-Type', type);
      x.upload.onprogress = function (e) { if (e.lengthComputable) onProgress(Math.round(e.loaded / e.total * 100)); };
      x.onload = function () { x.status < 300 ? ok() : no(new Error('The upload was refused. Try again.')); };
      x.onerror = function () { no(new Error('The upload was cut off. Check your connection and try again.')); };
      x.send(file);
    });
  };

  zones.forEach(function (z) {
    var note = z.querySelector('[data-song-note]'), input = z.querySelector('input[type=file]');
    var say = function (text, state) { note.textContent = text; z.dataset.state = state; };
    var upload = function (file) {
      if (!file || z.dataset.state === 'busy') return;
      if (z.dataset.hasSong === '1' && !confirm('Replace the song in ' + z.dataset.friend + '’s letter with “' + file.name + '”?')) return;
      var base = '/admin/friends/' + z.dataset.songDrop + '/song/';
      var save = z.closest('form') && z.closest('form').querySelector('button[type=submit]');
      busy++; if (save) save.disabled = true;
      say('Uploading ' + file.name + '…', 'busy');
      post(base + 'start', { name: file.name, size: file.size }).then(function (s) {
        return send(s.url, s.type, file, function (p) { say('Uploading ' + file.name + ' · ' + p + '%', 'busy'); })
          .then(function () { return post(base + 'finish', { path: s.path }); });
      }).then(function () {
        z.dataset.hasSong = '1';
        say('Song saved: ' + file.name, 'done');
        var box = document.querySelector('[data-song-current]');
        if (box) {
          box.hidden = false;
          var a = box.querySelector('audio'); a.src = a.dataset.src + '?t=' + Date.now();
          box.querySelector('input').checked = false;
        }
      }).catch(function (err) { say(err.message, 'error'); })
        .then(function () { busy--; if (save) save.disabled = false; });
    };
    var depth = 0;
    z.addEventListener('dragenter', function (e) { if (hasFiles(e)) { e.preventDefault(); depth++; z.classList.add('dropping'); } });
    z.addEventListener('dragleave', function (e) { if (hasFiles(e) && --depth <= 0) { depth = 0; z.classList.remove('dropping'); } });
    z.addEventListener('dragover', function (e) { if (hasFiles(e)) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; } });
    z.addEventListener('drop', function (e) {
      if (!hasFiles(e)) return;
      e.preventDefault(); depth = 0; z.classList.remove('dropping');
      upload(e.dataTransfer.files[0]);
    });
    if (input) input.addEventListener('change', function () { var f = input.files[0]; input.value = ''; upload(f); });
  });
})();

// Admin: save only the text that was edited on this page. Otherwise a tab opened
// before someone else filled the letter in would overwrite it with old blanks.
document.querySelectorAll('form[data-changed-only]').forEach(function (f) {
  var skipped = [];
  f.addEventListener('submit', function (e) {
    if (e.defaultPrevented) return;
    f.querySelectorAll('input.field:not([type=file]), textarea').forEach(function (i) {
      if (!i.disabled && i.value === i.defaultValue) { i.disabled = true; skipped.push(i); }
    });
  });
  window.addEventListener('pageshow', function () {
    skipped.forEach(function (i) { i.disabled = false; }); skipped = [];
    f.querySelector('button[type=submit]').disabled = false;
  });
});

// Special edition: a snowstorm that settles into drifts along the bottom.
// Most snow falls behind the letter so the words stay readable; some falls in front.
(function () {
  var root = document.querySelector('[data-storm]');
  if (!root) return;
  var back = root.querySelector('.storm-back'), front = root.querySelector('.storm-front');
  var b = back.getContext('2d'), f = front.getContext('2d');
  var still = matchMedia('(prefers-reduced-motion: reduce)').matches;
  var intro = document.querySelector('[data-wrapped]');
  var W = 0, H = 0, STEP = 4, pile = [], cap = [], flakes = [], last = 0, clock = 0;

  // One soft flake, drawn once and stamped everywhere: much cheaper than shapes.
  var dot = document.createElement('canvas'); dot.width = dot.height = 32;
  (function (c) {
    var g = c.createRadialGradient(16, 16, 0, 16, 16, 16);
    g.addColorStop(0, '#fff'); g.addColorStop(.5, 'rgba(240,246,253,.95)'); g.addColorStop(1, 'rgba(230,240,252,0)');
    c.fillStyle = g; c.fillRect(0, 0, 32, 32);
  })(dot.getContext('2d'));

  // Uneven drifts: never a flat line. Full height is a fifth of the screen.
  function shape(x) {
    return .68 + .15 * Math.sin(x / 97 + 1) + .1 * Math.sin(x / 41 + 4) + .07 * Math.sin(x / 211);
  }
  function reset(p, anywhere) {
    var near = Math.random(); near *= near; // mostly small, a few big ones close by
    p.front = Math.random() < .2;
    p.r = p.front ? 1 + near * 3.2 : .8 + near * 2.4;
    p.v = 130 + near * 230 + Math.random() * 40;
    p.a = .5 + near * .45;
    p.sway = Math.random() * 6.28;
    p.x = Math.random() * W;
    p.y = anywhere ? Math.random() * H : -10 - Math.random() * 60;
    return p;
  }
  function size() {
    var w = innerWidth, h = innerHeight, dpr = Math.min(devicePixelRatio || 1, 1.5), widthChanged = w !== W;
    W = w; H = h;
    [back, front].forEach(function (c) { c.width = W * dpr; c.height = H * dpr; c.getContext('2d').setTransform(dpr, 0, 0, dpr, 0, 0); });
    var n = Math.ceil(W / STEP) + 2, old = pile;
    cap = []; pile = [];
    for (var i = 0; i < n; i++) {
      cap[i] = H * .2 * shape(i * STEP);
      // A phone's address bar changes only the height: keep the snow that is there.
      pile[i] = still ? cap[i] : Math.min(cap[i], widthChanged || !old.length ? cap[i] * .22 : old[i]);
    }
    var want = still ? 0 : Math.round(Math.min(1100, Math.max(560, W * H / 700)));
    while (flakes.length < want) flakes.push(reset({}, true));
    flakes.length = want;
  }
  function settle(p) {
    var c = Math.round(p.x / STEP), spread = 5;
    for (var i = c - spread; i <= c + spread; i++) {
      if (i < 0 || i >= pile.length) continue;
      var room = 1 - pile[i] / cap[i];
      if (room > 0) pile[i] += p.r * .55 * room * (1 - Math.abs(i - c) / (spread + 1));
    }
  }
  function smooth() {
    for (var i = 1; i < pile.length - 1; i++) pile[i] += ((pile[i - 1] + pile[i + 1]) / 2 - pile[i]) * .04;
  }
  function drift(ctx, scale, mirrored, fill) {
    ctx.beginPath(); ctx.moveTo(0, H);
    for (var i = 0; i < pile.length; i++) ctx.lineTo(i * STEP, H - pile[mirrored ? pile.length - 1 - i : i] * scale);
    ctx.lineTo(W, H); ctx.closePath(); ctx.fillStyle = fill; ctx.fill();
  }
  function draw() {
    b.clearRect(0, 0, W, H); f.clearRect(0, 0, W, H);
    var covered = intro && intro.classList.contains('open');
    flakes.forEach(function (p) {
      var ctx = p.front || covered ? f : b;
      ctx.globalAlpha = p.a; ctx.drawImage(dot, p.x - p.r * 1.5, p.y - p.r * 1.5, p.r * 3, p.r * 3);
    });
    f.globalAlpha = 1;
    var g = f.createLinearGradient(0, H * .8, 0, H);
    g.addColorStop(0, '#f1f6fc'); g.addColorStop(1, '#a9bbd0');
    drift(f, 1.12, true, 'rgba(142,163,188,.75)');
    drift(f, 1, false, g);
  }
  function frame(now) {
    var dt = Math.max(0, Math.min(.05, (now - last) / 1000 || 0)); last = now; clock += dt;
    // Wind that leans one way, with gusts.
    var wind = 110 + 70 * Math.sin(clock * .31) + 110 * Math.max(0, Math.sin(clock * .83 + 2));
    flakes.forEach(function (p) {
      p.vx = wind * (p.v / 190) + 22 * Math.sin(clock * 1.7 + p.sway);
      p.x += p.vx * dt; p.y += p.v * dt;
      var i = Math.round(p.x / STEP), top = i >= 0 && i < pile.length ? pile[i] : 0;
      if (p.y >= H - top) { settle(p); reset(p); }
      else if (p.x > W + 8) p.x = -8;
      else if (p.x < -8) p.x = W + 8;
    });
    smooth(); draw();
    requestAnimationFrame(frame);
  }
  addEventListener('resize', function () { size(); if (still) draw(); });
  size(); draw();
  if (!still) requestAnimationFrame(frame);
})();
