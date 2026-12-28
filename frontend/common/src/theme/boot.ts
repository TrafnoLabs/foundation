// A script the foundation() Vite plugin puts into every app's index.html: it
// colours the empty page as this tab's, else this browser's, last theme did, before the bundle has loaded.
// Loaded by Vite in Node, so it imports nothing. A choice of System is left to
// index.css, which asks the operating system.

export const themeBoot = `try{var r=JSON.parse(sessionStorage.getItem('foundation.theme')||localStorage.getItem('foundation.theme'));if(r&&r.choice.app!=='system'&&/^#[0-9a-f]{6}$/i.test(r.background)){var e=document.documentElement;e.dataset.mode=r.mode==='dark'?'dark':'light';e.style.setProperty('--bg',r.background);if(/^#[0-9a-f]{6}$/i.test(r.text))e.style.setProperty('--text',r.text)}}catch(_){}`
