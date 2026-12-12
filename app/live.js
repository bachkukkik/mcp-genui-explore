// GenUI live fragments — two htmx patterns, no htmx.
// The wire contract is htmx's own: send HX-Request, get HTML back. That is
// what lets the real library drop in later, and what keeps every pattern
// progressively enhanced: with no script the server still renders a page.
(function () {
  'use strict';

  // One request shape. Same-origin credentials so the session cookie rides
  // along, and the header the server branches on.
  function ask(url, options) {
    var init = options || {};
    var headers = init.headers || {};
    headers['HX-Request'] = 'true';
    init.headers = headers;
    init.credentials = 'same-origin';
    return fetch(url, init);
  }

  // A refusal is not a fragment: the caller decides what to do instead.
  function html(response) {
    if (!response.ok) return Promise.resolve(null);
    return response.text();
  }

  // Active search: debounce, then replace the table body. data-live-pending
  // is the indicator — CSS dims the rows while the request is in flight.
  var timers = new WeakMap();

  document.addEventListener('input', function (event) {
    var input = event.target;
    if (!input.matches || !input.matches('[data-live-search]')) return;
    var target = document.getElementById(input.dataset.liveTarget);
    if (!target) return;
    clearTimeout(timers.get(input));
    timers.set(input, setTimeout(function () {
      var url = new URL(input.form ? input.form.action : location.href,
        location.href);
      if (input.name) url.searchParams.set(input.name, input.value);
      target.setAttribute('data-live-pending', '1');
      ask(url).then(html).then(function (body) {
        if (body !== null) target.innerHTML = body;
      }).catch(function () {
        // Keep the rows already on screen: the page still works.
      }).then(function () {
        target.removeAttribute('data-live-pending');
      });
    }, 250));
  });

  // Click to edit: replace the link with the form it points at.
  document.addEventListener('click', function (event) {
    var el = event.target;
    var link = el.closest && el.closest('[data-live-edit]');
    if (!link) return;
    event.preventDefault();
    ask(link.href).then(html).then(function (body) {
      if (body !== null) link.outerHTML = body;
      else location.reload();
    });
  });

  // Inline save: post the form, replace it with the read-only answer.
  document.addEventListener('submit', function (event) {
    var form = event.target;
    if (!form.matches || !form.matches('[data-live-form]')) return;
    event.preventDefault();
    ask(form.action, {method: 'POST', body: new FormData(form)})
      .then(html).then(function (body) {
        if (body !== null) form.outerHTML = body;
        else location.reload();
      });
  });
})();
