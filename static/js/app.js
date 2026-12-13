/* IRIS SCAN — the three interactions htmx cannot express here.
 *
 * The API serves CSP `script-src 'self'`: no inline handlers, no `new Function`,
 * so `hx-on:*` and `eval`-based htmx features are unavailable on purpose. Every
 * behaviour below therefore lives in this external file and degrades to plain
 * anchors (`/pods/:addr`) when JS is off.
 *
 *   1. registry row  -> route to the pod card (with a text-selection guard)
 *   2. address click -> copy on BOTH mouse buttons + a toast + a highlight
 *   3. SSE frames    -> .flash pulses only for values that really changed
 *   4. stream dot    -> lit while the SSE connection is up
 */
(function () {
  'use strict';

  /* ------------------------------------------------------------------ 1 -- */
  // Rows carry data-href (see views/partials/registry.tmpl). A click that lands
  // on a real control (anchor, button, htmx element), on an address (which
  // copies instead) or inside a text selection is left alone, so selecting
  // numbers in the table never navigates away.
  document.addEventListener('click', function (event) {
    var el = event.target;
    if (!el || !el.closest) return;
    var row = el.closest('tr[data-href]');
    if (!row) return;
    if (el.closest('a[href], button, input, select, textarea, [hx-get], [data-copy]')) return;
    if (String(window.getSelection())) return;
    var href = row.getAttribute('data-href');
    if (!href) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      window.open(href, '_blank', 'noopener');
      return;
    }
    event.preventDefault();
    window.location.href = href;
  });

  /* ------------------------------------------------------------------ 2 -- */
  var toast = null;
  var toastTimer = 0;

  function showToast(rect, text) {
    if (!toast) {
      toast = document.createElement('div');
      toast.className = 'copy-toast';
      toast.setAttribute('role', 'status');
      document.body.appendChild(toast);
    }
    toast.textContent = text;
    // position: fixed -> viewport coordinates, centred under the address and
    // clamped so it never hangs off the window.
    var left = Math.min(Math.max(rect.left + rect.width / 2, 72), window.innerWidth - 72);
    toast.style.left = left + 'px';
    toast.style.top = Math.min(rect.bottom + 6, window.innerHeight - 28) + 'px';
    toast.classList.remove('on');
    void toast.offsetWidth; // reflow: restart the transition on a reused toast
    toast.classList.add('on');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      toast.classList.remove('on');
    }, 1500);
  }

  // navigator.clipboard needs a secure context; on plain-HTTP dev hosts fall
  // back to the deprecated (but synchronous) execCommand path.
  function copyText(value) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(value);
    }
    return new Promise(function (resolve, reject) {
      var ta = document.createElement('textarea');
      ta.value = value;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try {
        ok = document.execCommand('copy');
      } catch (err) {
        ok = false;
      }
      ta.remove();
      ok ? resolve() : reject(new Error('copy rejected'));
    });
  }

  // One address = one copy, on either button. Left click copies (the row
  // navigation is suppressed above), right click copies instead of opening the
  // browser menu. A drag-selection is never treated as a click, so highlighting
  // part of an address still works.
  function copyFrom(source, event) {
    event.preventDefault();
    event.stopPropagation();
    if (String(window.getSelection())) return;
    var value = source.getAttribute('data-copy') || '';
    var rect = source.getBoundingClientRect();
    copyText(value).then(
      function () {
        source.classList.add('copied');
        setTimeout(function () {
          source.classList.remove('copied');
        }, 700);
        showToast(rect, 'COPIED');
      },
      function () {
        showToast(rect, 'COPY FAILED');
      }
    );
  }

  document.addEventListener('click', function (event) {
    if (event.button !== 0) return; // left button only; middle-click keeps opening the link
    var el = event.target;
    if (!el || !el.closest) return;
    var source = el.closest('[data-copy]');
    if (!source) return;
    // A keyboard click on an anchor must keep native navigation; a button has
    // none, so Enter copies.
    if (!event.detail && source.closest('a[href]')) return;
    copyFrom(source, event);
  });

  document.addEventListener('contextmenu', function (event) {
    var el = event.target;
    if (!el || !el.closest) return;
    var source = el.closest('[data-copy]');
    if (!source) return;
    copyFrom(source, event);
  });

  /* ------------------------------------------------------------------ 3 -- */
  // The SSE default frame re-renders rail + cards every tick. Snapshot the
  // keyed values before the swap, then drop the .flash class from every value
  // that did not move — done in `htmx:before:settle`, which htmx fires right
  // after insertion and before the browser paints, so unchanged numbers stay
  // perfectly still and only real updates glow.
  var prevFlash = null;

  function liveZone(event) {
    return event.target && event.target.id === 'live';
  }

  document.addEventListener('htmx:before:swap', function (event) {
    if (!liveZone(event)) return;
    prevFlash = Object.create(null);
    document.querySelectorAll('[data-flash]').forEach(function (node) {
      prevFlash[node.getAttribute('data-flash')] = node.textContent;
    });
  });

  document.addEventListener('htmx:before:settle', function (event) {
    if (!liveZone(event) || !prevFlash) return;
    document.querySelectorAll('[data-flash]').forEach(function (node) {
      var key = node.getAttribute('data-flash');
      if (prevFlash[key] === node.textContent) node.classList.remove('flash');
    });
    prevFlash = null;
  });

  /* ------------------------------------------------------- stream status --- */
  // The dot lives in the rail, which every tick re-renders — so the state is
  // kept here and repainted after each swap. Hidden on pages outside the zone.
  var streamUp = false;

  function paintLive() {
    var inZone = !!document.getElementById('live');
    document.querySelectorAll('[data-live]').forEach(function (node) {
      node.hidden = !inZone;
      node.classList.toggle('on', inZone && streamUp);
    });
  }

  document.addEventListener('htmx:sse:after:connection', function () {
    streamUp = true;
    paintLive();
  });
  document.addEventListener('htmx:sse:error', function () {
    streamUp = false;
    paintLive();
  });
  document.addEventListener('htmx:sse:close', function () {
    streamUp = false;
    paintLive();
  });
  document.addEventListener('htmx:after:swap', function (event) {
    if (liveZone(event)) paintLive();
  });
  paintLive();
})();