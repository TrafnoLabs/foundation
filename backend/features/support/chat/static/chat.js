(function () {
  var conf = /*conf*/null
  if (!conf || window.axiomChat) return
  window.axiomChat = true
  var frame, open = false
  var host = document.createElement('div')
  var root = host.attachShadow ? host.attachShadow({ mode: 'closed' }) : host
  var set = function (el, css) { for (var k in css) el.style[k] = css[k] }
  var button = document.createElement('button')
  button.type = 'button'
  button.setAttribute('aria-expanded', 'false')
  button.setAttribute('aria-label', conf.title)
  button.title = conf.title
  button.innerHTML = '<svg width="28" height="28" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M20 2H4a2 2 0 0 0-2 2v18l4-4h14a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2z"/></svg>'
  set(button, { position: 'fixed', right: '20px', bottom: '20px', width: '56px', height: '56px', border: '0', borderRadius: '50%', cursor: 'pointer', zIndex: '2147483000', background: conf.back, color: conf.front, boxShadow: '0 2px 12px rgba(0,0,0,.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: '0' })
  var badge = document.createElement('span')
  badge.hidden = true
  set(badge, { position: 'absolute', top: '-4px', right: '-4px', minWidth: '20px', height: '20px', padding: '0 5px', boxSizing: 'border-box', borderRadius: '10px', background: '#b3261e', color: '#ffffff', font: '600 12px/20px system-ui, sans-serif', textAlign: 'center' })
  button.appendChild(badge)
  var place = function () {
    if (!frame) return
    var phone = window.innerWidth < 520
    set(frame, phone
      ? { right: '0', bottom: '0', width: '100%', height: '100%', borderRadius: '0' }
      : { right: '20px', bottom: '88px', width: '380px', height: 'min(600px, calc(100vh - 108px))', borderRadius: '12px' })
    button.style.display = open && phone ? 'none' : 'flex'
  }
  // which page the visitor is on, without what follows its path
  var tell = function () {
    if (frame && frame.contentWindow) frame.contentWindow.postMessage({ type: 'axiom-chat-page', page: location.origin + location.pathname, title: document.title.slice(0, 200), open: open }, conf.origin)
  }
  var show = function (yes) {
    open = yes
    if (yes && !frame) {
      frame = document.createElement('iframe')
      frame.src = conf.origin + conf.path
      frame.title = conf.title
      set(frame, { position: 'fixed', border: '0', zIndex: '2147483001', boxShadow: '0 8px 40px rgba(0,0,0,.4)', background: 'transparent', colorScheme: 'normal' })
      frame.addEventListener('load', tell)
      root.appendChild(frame)
    }
    if (frame) frame.style.display = yes ? 'block' : 'none'
    button.setAttribute('aria-expanded', yes ? 'true' : 'false')
    place()
    tell()
    if (yes) frame.focus(); else button.focus()
  }
  button.addEventListener('click', function () { show(!open) })
  window.addEventListener('resize', place)
  window.addEventListener('message', function (e) {
    if (e.origin !== conf.origin || !frame || e.source !== frame.contentWindow) return
    if (e.data && e.data.type === 'axiom-chat-close') show(false)
    if (e.data && e.data.type === 'axiom-chat-unread') {
      var n = Math.max(0, Math.min(99, Number(e.data.count) || 0))
      badge.textContent = String(n); badge.hidden = !n
      button.setAttribute('aria-label', n ? conf.title + ', ' + n + ' new' : conf.title)
    }
  })
  root.appendChild(button)
  var add = function () { document.body.appendChild(host) }
  if (document.body) add(); else document.addEventListener('DOMContentLoaded', add)
})()
