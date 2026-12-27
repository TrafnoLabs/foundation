/* The EPUB reader's script (forge 81n-1). A book reads without it; with it
   there are pages to turn, settings that change as they are touched, and a
   place kept to the paragraph. It is written as browsers of 2017 read it
   (ES5, no fetch), since the phones it is for were never updated: a test
   looks for anything newer. */
(function () {
  'use strict'
  var body = document.body, root = document.documentElement
  var data = body.dataset

  // The session is shorter than a chapter may take to read, so it is renewed
  // as the reader's own client would.
  var renewed = Date.now()
  function renew(then) {
    if (!data.refresh) { if (then) then(true); return }
    var x = new XMLHttpRequest()
    x.open('POST', data.refresh)
    x.setRequestHeader('Content-Type', 'application/json')
    x.onload = function () { if (x.status < 300) renewed = Date.now(); if (then) then(x.status < 300) }
    x.onerror = function () { if (then) then(false) }
    x.send('{}')
  }
  function old() { return data.refresh && Date.now() - renewed > 9 * 60 * 1000 }
  setInterval(function () { if (old() && !document.hidden) renew() }, 30 * 1000)
  document.addEventListener('visibilitychange', function () { if (old() && !document.hidden) renew() })
  function go(url, stay) {
    function leave() { if (stay) location.href = url; else location.replace(url) }
    if (old()) renew(leave); else leave()
  }
  if (data.again) {
    // the page asked for is this same address, once the session is renewed;
    // tried once, so a session that has ended says so
    var tried = 'reader-again', last = 0
    try { last = Number(sessionStorage.getItem(tried)) || 0 } catch (e) { last = Date.now() }
    if (Date.now() - last > 60 * 1000) {
      try { sessionStorage.setItem(tried, String(Date.now())) } catch (e) { return }
      renew(function (ok) { if (ok) location.reload() })
    }
    return
  }
  if (!body.classList.contains('reading')) return

  function form(values) {
    var out = []
    for (var k in values) out.push(encodeURIComponent(k) + '=' + encodeURIComponent(values[k]))
    return out.join('&')
  }
  function post(path, text, again) {
    var x = new XMLHttpRequest()
    x.open('POST', data.base + path)
    x.setRequestHeader('Content-Type', 'application/x-www-form-urlencoded')
    x.onload = function () { if (x.status === 401 && !again) renew(function (ok) { if (ok) post(path, text, true) }) }
    x.send(text)
  }

  var view = document.getElementById('view'), book = document.getElementById('book')
  var header = document.querySelector('header'), footer = document.querySelector('footer')
  var prev = document.getElementById('prev'), next = document.getElementById('next')
  var page = Number(data.page), before = Number(data.before), words = Number(data.words), all = Number(data.all)
  var blocks = [], one
  for (var i = 0; (one = document.getElementById('b' + i)); i++) blocks.push(one)
  var at = Number(data.block) || 0, col = 0, cols = 1, wide = 1, paged = false
  var rtl = book.getAttribute('dir') === 'rtl' ? -1 : 1

  // columnOf is the screen an element begins on.
  function columnOf(el) {
    var r = el.getBoundingClientRect(), b = book.getBoundingClientRect()
    var from = rtl > 0 ? r.left - b.left : b.right - r.right
    return Math.min(cols - 1, Math.max(0, Math.floor((from + 1) / wide)))
  }
  function seen() {
    // the block the reader is at: the first that begins on this screen,
    // else the one that runs over it
    var last = 0, k, top
    if (paged) {
      for (k = 0; k < blocks.length; k++) {
        var c = columnOf(blocks[k])
        if (c === col) return k
        if (c > col) break
        last = k
      }
      return last
    }
    top = header.getBoundingClientRect().bottom
    for (k = 0; k < blocks.length; k++) {
      var r = blocks[k].getBoundingClientRect()
      if (r.bottom > top + 4) return k
    }
    return Math.max(0, blocks.length - 1)
  }
  var far = 0
  function tell() {
    var within
    if (paged) within = (col + 1) / cols
    else {
      var h = root.scrollHeight - window.innerHeight
      within = h > 0 ? Math.min(1, window.pageYOffset / h) : 1
    }
    var p = all ? 100 * (before + within * words) / all : 0
    far = Math.max(0, Math.min(100, Math.floor(p + 0.0001)))
    document.getElementById('percent').textContent = far + '%'
  }
  var waiting = 0, kept = -1
  function keep() {
    at = seen()
    tell()
    clearTimeout(waiting)
    waiting = setTimeout(function () {
      waiting = 0
      // loaded again, the page opens here
      if (window.history && history.replaceState) history.replaceState(null, '', location.pathname + '?at=' + at + '#b' + at)
      if (at !== kept) { kept = at; post('/place', form({ page: page, block: at, percent: far })) }
    }, 700)
  }
  window.addEventListener('pagehide', function () {
    if (!waiting || at === kept) return
    clearTimeout(waiting)
    waiting = 0
    if (navigator.sendBeacon) navigator.sendBeacon(data.base + '/place', new Blob([form({ page: page, block: at, percent: far })], { type: 'application/x-www-form-urlencoded' }))
  })

  function show(n) {
    col = Math.max(0, Math.min(cols - 1, n))
    book.style.webkitTransform = book.style.transform = 'translateX(' + -rtl * col * wide + 'px)'
    prev.classList.toggle('none', col === 0 && !prev.getAttribute('href'))
    next.classList.toggle('none', col === cols - 1 && !next.getAttribute('href'))
  }
  // lay puts the chapter in columns as wide as the screen.
  function lay() {
    var s = book.style
    if (!paged) {
      s.height = s.webkitColumnWidth = s.columnWidth = s.webkitColumnGap = s.columnGap = s.webkitTransform = s.transform = s.paddingLeft = s.paddingRight = ''
      view.style.top = view.style.height = ''
      return
    }
    var top = header.offsetHeight + 8, high = window.innerHeight - top - footer.offsetHeight
    wide = window.innerWidth
    var part = parseFloat(getComputedStyle(root).getPropertyValue('--side')) / 100 || 0.08
    // lines longer than some 720 px are hard to follow
    var side = Math.floor(Math.max(wide * part, (wide - 720) / 2))
    view.style.top = top + 'px'
    view.style.height = high + 'px'
    s.paddingLeft = s.paddingRight = side + 'px'
    // a page is whole lines, so none is cut at its foot
    var line = parseFloat(getComputedStyle(book).lineHeight) || 30
    var tall = Math.max(line, Math.floor((high - 12) / line) * line)
    s.height = tall + 'px'
    root.style.setProperty('--tall', Math.floor(tall - 8) + 'px')
    s.webkitColumnWidth = s.columnWidth = (wide - 2 * side) + 'px'
    s.webkitColumnGap = s.columnGap = 2 * side + 'px'
    s.webkitTransform = s.transform = 'none'
    cols = Math.max(1, Math.round(book.scrollWidth / wide))
  }
  function to(el) {
    if (!el) return
    if (paged) show(columnOf(el)); else window.scrollTo(0, el.getBoundingClientRect().top + window.pageYOffset - header.offsetHeight - 8)
  }
  function again() { var k = at; lay(); to(blocks[k]); at = k; tell() }

  function turn(by) {
    if (by > 0 && col < cols - 1) show(col + 1)
    else if (by < 0 && col > 0) show(col - 1)
    else {
      var link = (by > 0 ? next : prev).getAttribute('href')
      if (link) go(link + (by < 0 ? '#end' : ''))
      return
    }
    keep()
  }
  prev.addEventListener('click', function (e) { if (paged) { e.preventDefault(); turn(-1) } })
  next.addEventListener('click', function (e) { if (paged) { e.preventDefault(); turn(1) } })

  var sheet = document.getElementById('look'), settings = sheet.querySelector('form')
  function closed() { if (sheet.open || sheet.hasAttribute('open')) { sheet.removeAttribute('open'); return true } return false }

  function selecting() { var s = window.getSelection && window.getSelection(); return !!s && String(s).length > 0 }
  view.addEventListener('click', function (e) {
    if (closed()) return
    for (var n = e.target; n && n !== view; n = n.parentNode) if (n.tagName === 'A') return
    if (!paged || selecting()) return
    var x = e.clientX / window.innerWidth
    if (x < 0.3) turn(-rtl); else turn(rtl)
  })
  // words selected can be talked about where the book was shared
  var say = document.getElementById('say'), offered = 0
  if (say) {
    var ask = say.getAttribute('href')
    document.addEventListener('selectionchange', function () {
      clearTimeout(offered)
      offered = setTimeout(function () {
        var s = window.getSelection(), t = String(s).replace(/\s+/g, ' ').trim()
        say.hidden = !t || t.length > 2000 || !s.anchorNode || !book.contains(s.anchorNode) || !book.contains(s.focusNode)
        t = encodeURIComponent(t)
        // an address has room for so much; the rest is copied by hand
        say.setAttribute('href', ask + (t.length < 6000 ? '&text=' + t : ''))
      }, 250)
    })
    // the press itself takes the selection away on some phones
    say.addEventListener('mousedown', function (e) { e.preventDefault() })
  }
  var from = null
  view.addEventListener('touchstart', function (e) { from = e.touches.length === 1 ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null }, { passive: true })
  view.addEventListener('touchend', function (e) {
    if (!from || !paged || selecting() || (window.visualViewport && window.visualViewport.scale > 1.05)) return
    var t = e.changedTouches[0], dx = t.clientX - from.x, dy = t.clientY - from.y
    from = null
    if (Math.abs(dx) > 40 && Math.abs(dx) > 1.5 * Math.abs(dy)) { e.preventDefault(); turn(dx < 0 ? rtl : -rtl) }
  })
  document.addEventListener('keydown', function (e) {
    var k = e.key
    if (k === 'Escape' && closed()) { sheet.querySelector('summary').focus(); return }
    if (!paged || e.altKey || e.ctrlKey || e.metaKey || /^(INPUT|BUTTON|SUMMARY|TEXTAREA)$/.test(e.target.tagName)) return
    if (k === 'ArrowRight') turn(rtl)
    else if (k === 'ArrowLeft') turn(-rtl)
    else if (k === 'PageDown' || (k === ' ' && !e.shiftKey)) turn(1)
    else if (k === 'PageUp' || k === ' ') turn(-1)
    else return
    e.preventDefault()
  })
  // a screen reader or the Tab key moves what is in view; the page follows
  view.addEventListener('scroll', function () {
    if (!paged || !view.scrollLeft) return
    var n = Math.round(rtl * view.scrollLeft / wide)
    view.scrollLeft = 0
    if (n) { show(col + n); keep() }
  })
  view.addEventListener('focusin', function (e) { if (paged && e.target !== view) { view.scrollLeft = 0; show(columnOf(e.target)) } })
  book.addEventListener('click', function (e) {
    // a link to this same chapter turns to its page
    var a = e.target
    while (a && a !== book && a.tagName !== 'A') a = a.parentNode
    if (!a || a === book || !a.hash || a.pathname !== location.pathname) return
    var el = document.getElementById(a.hash.slice(1))
    if (el) { e.preventDefault(); e.stopPropagation(); to(el); keep() }
  })

  // The settings, as they are touched.
  function light(c) {
    var n = parseInt(c.slice(1), 16), v = [n >> 16, (n >> 8) & 255, n & 255].map(function (x) { x /= 255; return x <= 0.04045 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4) })
    return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]
  }
  var saving = 0
  function changed(e) {
    if (e && (e.target.name === 'back' || e.target.name === 'text')) settings.querySelector('input[name=colors][value=own]').checked = true
    var values = { script: '1' }, fields = settings.elements, back = '', text = ''
    for (var k = 0; k < fields.length; k++) {
      var f = fields[k]
      if (!f.name || f.name === 'here' || (f.type === 'radio' && !f.checked)) continue
      values[f.name] = f.value
      if (f.type !== 'radio') continue
      var name = f.parentNode.parentNode.parentNode.getAttribute('data-var')
      if (name) root.style.setProperty(name, f.getAttribute('data-value'))
      if (f.name === 'colors') { back = f.getAttribute('data-value'); text = f.getAttribute('data-text') }
    }
    if (values.colors === 'own') { back = values.back.toLowerCase(); text = values.text.toLowerCase() }
    if (/^#[0-9a-f]{6}$/.test(back) && /^#[0-9a-f]{6}$/.test(text)) {
      root.style.setProperty('--back', back)
      root.style.setProperty('--text', text)
      var x = light(back), y = light(text)
      root.style.setProperty('--bar', x > 0.18 ? '#1c1c1e' : '#f2f2f7')
      document.getElementById('faint').hidden = (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05) >= 4.5
    }
    body.classList.toggle('even', values.align === 'justify')
    mode(values.turn !== 'scroll')
    again()
    clearTimeout(saving)
    saving = setTimeout(function () { post('/look', form(values)) }, 400)
    if (document.fonts && document.fonts.ready) document.fonts.ready.then(again)
  }
  function mode(pages) {
    paged = pages
    body.classList.toggle('paged', pages)
    body.classList.toggle('scroll', !pages)
    if ('scrollRestoration' in history) history.scrollRestoration = 'manual'
  }
  settings.classList.add('live')
  settings.addEventListener('change', changed)
  settings.addEventListener('input', changed)
  settings.addEventListener('submit', function (e) { e.preventDefault(); changed(); closed() })
  settings.querySelector('.done').addEventListener('click', closed)

  // Where to begin: a place the address names, the chapter's end when it was
  // come to from the one after it, else its beginning.
  mode(!body.classList.contains('scroll'))
  lay()
  var name = location.hash.slice(1), begin = name && document.getElementById(name)
  if (name === 'end' && paged) show(cols - 1)
  else if (begin) to(begin)
  else show(0)
  at = kept = seen()
  if (name === 'end' || (begin && !/^b\d+$/.test(name))) { kept = -1; keep() }
  else {
    // the page before may still be telling where it was left
    var first = begin ? +name.slice(1) : at
    waiting = setTimeout(function () { waiting = 0; post('/place', form({ page: page, block: first, percent: far })) }, 700)
  }
  tell()
  // the fonts and pictures that come later move the text
  function settle() { var k = at; lay(); if (name === 'end' && paged) { show(cols - 1); at = seen() } else to(blocks[k] || begin); tell() }
  if (document.fonts && document.fonts.ready) document.fonts.ready.then(settle)
  window.addEventListener('load', settle)
  var sized = 0
  window.addEventListener('resize', function () { clearTimeout(sized); sized = setTimeout(again, 150) })
  window.addEventListener('scroll', function () { if (!paged) keep() }, { passive: true })
  body.classList.add('ready')
})()
