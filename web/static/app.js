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
  var LEN = 4200, idx = -1, start = 0, held = 0, raf = 0, paused = false;
  slides.forEach(function () { bars.appendChild(document.createElement('span')); });
  var barEls = [].slice.call(bars.children);

  function show(i) {
    if (i >= slides.length) return close();
    if (i < 0) i = 0;
    slides.forEach(function (s, j) { s.classList.toggle('on', j === i); s.classList.toggle('past', j < i); });
    barEls.forEach(function (b, j) { b.style.setProperty('--fill', j < i ? '100%' : '0%'); });
    idx = i; start = performance.now(); held = 0;
    w.classList.toggle('light', slides[i].hasAttribute('data-light'));
    if (slides[i].hasAttribute('data-song-slide') && audio && audio.paused) {
      var p = audio.play(); if (p && p.catch) p.catch(function () {});
    }
  }
  function tick(now) {
    if (!paused) {
      var t = Math.min(1, (now - start - held) / (+slides[idx].dataset.len || LEN));
      if (barEls[idx]) barEls[idx].style.setProperty('--fill', (t * 100) + '%');
      if (t >= 1 && !slides[idx].querySelector('.w-open')) show(idx + 1);
    }
    raf = requestAnimationFrame(tick);
  }
  function open() {
    document.body.classList.add('w-lock');
    w.classList.remove('closing'); w.classList.add('open');
    show(0); cancelAnimationFrame(raf); raf = requestAnimationFrame(tick);
    w.querySelector('.w-skip').focus({ preventScroll: true });
  }
  function close() {
    cancelAnimationFrame(raf);
    w.classList.add('closing');
    setTimeout(function () { w.classList.remove('open', 'closing'); document.body.classList.remove('w-lock'); }, 550);
    window.scrollTo(0, 0);
  }

  var pauseAt = 0;
  w.addEventListener('pointerdown', function () { paused = true; pauseAt = performance.now(); });
  w.addEventListener('pointerup', function () { if (paused) { held += performance.now() - pauseAt; paused = false; } });
  w.addEventListener('click', function (e) {
    if (e.target.closest('[data-skip]')) { e.stopPropagation(); return close(); }
    hint.classList.add('gone');
    var x = e.clientX / window.innerWidth;
    // first tap anywhere counts as a gesture, so the song can start on its slide
    if (x < 0.3) show(idx - 1); else show(idx + 1);
  });
  document.addEventListener('keydown', function (e) {
    if (!w.classList.contains('open')) return;
    if (e.key === 'Escape') close();
    else if (e.key === 'ArrowRight' || e.key === ' ') { e.preventDefault(); show(idx + 1); }
    else if (e.key === 'ArrowLeft') show(idx - 1);
  });
  if (replay) replay.addEventListener('click', open);
  open();
})();
