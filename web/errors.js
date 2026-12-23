<script>
// Tells File Drop when a script on this page fails, for its crash reports. It
// goes no further than the machine that served the page, which drops it unless
// crash reports are switched on there. What is sent is the kind of error and
// where in this page it happened: not its text, not the address, and nothing
// about this device.
(function () {
  var page = '{{page}}', version = '{{version}}', sent = 0;

  // The calls in a stack that are in this page itself, as [function, line].
  // Everything else - an extension, say - is none of our business.
  function calls(stack) {
    var out = [];
    String(stack || '').split('\n').forEach(function (l) {
      var m = /^\s*(?:at )?(?:(.*?)[ @]\(?|\()?(https?:\/\/[^\s()]+):(\d+):\d+\)?$/.exec(l);
      if (m && m[2].split(/[?#]/)[0] === location.origin + location.pathname) {
        out.push([m[1] || '', Number(m[3])]);
      }
    });
    return out;
  }

  // Lines are counted from this one, because what the server puts in the page
  // above here varies.
  var here = calls(new Error().stack)[0];

  function report(e) {
    if (!here || !e || !e.stack || sent >= 5 || !window.fetch) return;
    var at = calls(e.stack).slice(0, 30).map(function (c) { return [c[0], c[1] - here[1]]; });
    if (!at.length) return;
    sent++;
    fetch('/page-error', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ page: page, version: version, name: String(e.name), calls: at })
    }).catch(function () { /* it was only a report */ });
  }

  window.addEventListener('error', function (ev) { report(ev.error); });
  window.addEventListener('unhandledrejection', function (ev) { report(ev.reason); });
})();
</script>
