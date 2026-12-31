// The public form page's behaviour. Without this script every field and
// every step shows, files go with the submission, and the server drops
// answers to hidden fields; with it:
//   - each field shows only while its condition holds over the answers
//     above it;
//   - a form with steps shows one step at a time, with Back and Next;
//   - a file is uploaded as soon as it is chosen, and the submission
//     carries the signed reference the server gives back;
//   - in an iframe (embed.js) the page posts its height to its parent;
//   - a confirmation with a redirect counts its seconds down and goes
//     there, taking the page it is embedded on along (embed.js does it);
//   - while the form is under attack the page solves its challenge
//     (sha256(stamp ":" n) starting with data-pow zero bits) as soon as it
//     loads, and sending waits until it is solved;
//   - on a form that has somewhere to ask (data-offer), what fits the
//     words being written is offered to read, before they are sent;
//   - a page sent within data-wait milliseconds, which the server would
//     drop as a bot's, is held until then: a link can come with its answer
//     chosen, and a person sends that at once.
(function () {
  function postHeight() {
    if (window.parent === window) return
    window.parent.postMessage({ type: 'axiom-form-height', height: document.documentElement.scrollHeight }, '*')
  }
  if (window.parent !== window) {
    if (window.ResizeObserver) new ResizeObserver(postHeight).observe(document.documentElement)
    window.addEventListener('load', postHeight)
    postHeight()
  }

  // The redirect after a confirmation
  var next = document.getElementById('next')
  if (next) {
    var link = document.getElementById('go'), count = document.getElementById('count')
    var until = Date.now() + Number(next.getAttribute('data-seconds')) * 1000
    var leave = function () {
      // replace: Back returns to the form, not to the countdown
      if (window.parent === window) { location.replace(link.href); return }
      // embed.js moves the page the form is on; without it the frame tries,
      // and where the browser refuses the link stays
      window.parent.postMessage({ type: 'axiom-form-redirect', url: link.href }, '*')
      count.textContent = 'a moment'
      setTimeout(function () { try { window.top.location.href = link.href } catch (e) { /* refused */ } }, 500)
    }
    var tick = function () {
      var left = Math.ceil((until - Date.now()) / 1000)
      if (left <= 0) { leave(); return }
      count.textContent = left + (left === 1 ? ' second' : ' seconds')
      setTimeout(tick, (until - Date.now()) % 1000 || 1000)
    }
    tick()
  }

  var form = document.getElementById('form')
  if (!form) return
  var ready = Date.now() + Number(form.getAttribute('data-wait') || 0) + 200, held = false
  form.addEventListener('submit', function (e) {
    var left = ready - Date.now()
    if (left <= 0 || !form.requestSubmit) return
    e.preventDefault(); e.stopImmediatePropagation()
    if (held) return
    held = true
    form.setAttribute('aria-busy', 'true')
    setTimeout(function () { held = false; form.removeAttribute('aria-busy'); form.requestSubmit() }, left)
  })
  var fields = form.querySelectorAll('[data-field]')
  function answers() {
    var out = {}
    for (var i = 0; i < fields.length; i++) {
      var f = fields[i], id = f.getAttribute('data-field'), kind = f.getAttribute('data-input')
      if (f.hidden) continue
      var inputs = f.querySelectorAll('[name="' + id + '"]')
      if (kind === 'checkbox') { out[id] = inputs.length > 0 && inputs[0].checked; continue }
      if (kind === 'checkboxes') {
        var list = []
        for (var j = 0; j < inputs.length; j++) if (inputs[j].checked) list.push(inputs[j].value)
        if (list.length) out[id] = list
        continue
      }
      if (inputs.length && inputs[0].value !== '') out[id] = kind === 'number' && f.getAttribute('data-kind') === 'number' ? Number(inputs[0].value) : inputs[0].value
    }
    return out
  }
  function update() {
    var a = {}
    for (var i = 0; i < fields.length; i++) {
      var f = fields[i], c = f.getAttribute('data-condition')
      var show = !c || holds(JSON.parse(c), a)
      f.hidden = !show
      var controls = f.querySelectorAll('input, select, textarea')
      for (var j = 0; j < controls.length; j++) controls[j].disabled = !show
      if (show) a = answers()
    }
  }
  form.addEventListener('input', update)
  form.addEventListener('change', update)
  update()

  // Steps
  var steps = form.querySelectorAll('[data-step]')
  var at = 0
  if (steps.length > 1) {
    form.classList.add('js-steps')
    var nav = form.querySelector('.nav'), send = nav.querySelector('[type=submit]')
    var back = document.createElement('button')
    back.type = 'button'; back.className = 'back'; back.textContent = 'Back'
    var next = document.createElement('button')
    next.type = 'button'; next.textContent = 'Next'
    nav.insertBefore(back, send); nav.insertBefore(next, send)
    var show = function (i, focus) {
      at = Math.max(0, Math.min(steps.length - 1, i))
      for (var j = 0; j < steps.length; j++) steps[j].hidden = j !== at
      back.hidden = at === 0
      next.hidden = at === steps.length - 1
      send.hidden = at !== steps.length - 1
      if (focus) steps[at].querySelector('h2').focus()
      postHeight()
    }
    back.addEventListener('click', function () { show(at - 1, true) })
    next.addEventListener('click', function () { show(at + 1, true) })
    // Enter on an earlier step moves on rather than sending
    form.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && at < steps.length - 1 && e.target.tagName === 'INPUT' && e.target.type !== 'file') {
        e.preventDefault(); show(at + 1, true)
      }
    })
    // open the first step with a problem, else the first
    var first = 0, bad = form.querySelector('[aria-invalid=true], .error')
    for (var k = 0; bad && k < steps.length; k++) if (steps[k].contains(bad)) { first = k; break }
    show(first, false)
  }

  // The challenge: solved in the background from page load
  var pow = form.querySelector('[data-pow]')
  if (pow && window.crypto && crypto.subtle && window.TextEncoder) {
    var bitsNeeded = Number(pow.getAttribute('data-pow'))
    var seed = form.querySelector('[name=_stamp]').value + ':'
    var enc = new TextEncoder()
    var zeros = function (buf) {
      var b = new Uint8Array(buf), n = 0
      for (var i = 0; i < b.length; i++) {
        if (b[i] === 0) { n += 8; continue }
        for (var m = 0x80; m && !(b[i] & m); m >>= 1) n++
        return n
      }
      return n
    }
    var solving = new Promise(function (done) {
      var n = 0
      var batch = function () {
        var tries = []
        for (var i = 0; i < 512; i++) tries.push(crypto.subtle.digest('SHA-256', enc.encode(seed + (n + i))))
        Promise.all(tries).then(function (sums) {
          for (var i = 0; i < sums.length; i++) if (zeros(sums[i]) >= bitsNeeded) { pow.value = String(n + i); done(); return }
          n += sums.length
          setTimeout(batch, 0)
        })
      }
      batch()
    })
    var waiting = false
    form.addEventListener('submit', function (e) {
      if (pow.value) return
      e.preventDefault()
      if (waiting) return
      waiting = true
      var send = form.querySelector('[type=submit]')
      var note = document.createElement('p')
      note.className = 'help'; note.setAttribute('role', 'status'); note.textContent = 'Checking your browser before sending…'
      send.parentNode.appendChild(note)
      send.disabled = true
      solving.then(function () {
        send.disabled = false; note.remove(); waiting = false
        if (!form.querySelector('[data-busy]')) form.submit() // a file still uploading: the person sends again
      })
    })
  }

  // Something to read that may answer what is being written
  var offers = form.getAttribute('data-offer'), offer = document.getElementById('offer')
  if (offers && offer && window.fetch) {
    var asking = 0, turn = 0
    var offered = function (list) {
      var ul = offer.querySelector('ul'); ul.textContent = ''
      list.forEach(function (o) {
        var li = document.createElement('li'), a = document.createElement('a')
        a.href = o.link; a.target = '_blank'; a.rel = 'noopener'; a.textContent = o.title; li.appendChild(a)
        if (o.summary) { var s = document.createElement('span'); s.textContent = ' ' + o.summary; li.appendChild(s) }
        ul.appendChild(li)
      })
      offer.hidden = !list.length
      postHeight()
    }
    form.addEventListener('input', function (e) {
      if (!e.target.closest('[data-asks]')) return
      clearTimeout(asking)
      var mine = ++turn, parts = []
      Array.prototype.forEach.call(form.querySelectorAll('[data-asks]'), function (f) {
        var i = f.querySelector('input, textarea')
        if (!f.hidden && i && i.value.trim()) parts.push(i.value.trim())
      })
      var text = parts.join('\n')
      if (text.length < 8) { offered([]); return }
      asking = setTimeout(function () {
        fetch(offers, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ text: text }), credentials: 'omit' }).then(function (r) { return r.ok ? r.json() : {} }).then(function (got) {
          if (mine === turn) offered(got.articles || [])
        }).catch(function () { /* nothing is offered */ })
      }, 700)
    })
  }

  // Uploads as soon as a file is chosen
  var upload = form.getAttribute('data-upload')
  var stamp = form.querySelector('[name=_stamp]')
  if (upload && window.fetch && window.FormData) {
    form.addEventListener('submit', function (e) {
      var busy = form.querySelector('[data-busy]')
      if (busy) { e.preventDefault(); var n = busy.closest('[data-field]').querySelector('.attached'); n.textContent = 'Wait until the file is uploaded, then send.' }
    })
    var inputs = form.querySelectorAll('input[type=file]')
    for (var i = 0; i < inputs.length; i++) inputs[i].addEventListener('change', function (e) {
      var input = e.target, id = input.name || input.getAttribute('data-name')
      var box = input.closest('[data-field]'), note = box.querySelector('.attached')
      var file = input.files && input.files[0]
      if (!file) return
      input.setAttribute('data-name', id)
      var body = new FormData()
      body.append('field', id); body.append('_stamp', stamp.value); body.append('file', file)
      note.hidden = false; note.textContent = 'Uploading ' + file.name + '…'
      note.setAttribute('role', 'status')
      input.setAttribute('data-busy', '1')
      fetch(upload, { method: 'POST', body: body, credentials: 'omit' }).then(function (r) {
        return r.json().then(function (j) { return { ok: r.ok, j: j } })
      }).then(function (res) {
        input.removeAttribute('data-busy')
        if (!res.ok) { note.textContent = res.j.error || 'The file could not be attached.'; return }
        var hidden = box.querySelector('input[type=hidden][name="' + id + '"]')
        if (!hidden) { hidden = document.createElement('input'); hidden.type = 'hidden'; hidden.name = id; box.insertBefore(hidden, input) }
        hidden.value = res.j.ref
        input.removeAttribute('name') // the reference goes instead of the file
        input.value = ''
        note.textContent = 'Attached: ' + res.j.name + ' (' + res.j.sizeText + '). Choose another file to replace it.'
      }, function () {
        input.removeAttribute('data-busy')
        note.textContent = 'The file will be sent with your answers.'
      })
    })
  }
})()
