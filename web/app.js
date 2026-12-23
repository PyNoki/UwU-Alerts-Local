(function () {
'use strict';

const $ = (sel, root=document) => root.querySelector(sel);
const $$ = (sel, root=document) => Array.from(root.querySelectorAll(sel));
const ui = $('#main'), modal = $('#dialog');
const repo = 'https://github.com/PyNoki/UwU-Alerts-Local';
const pages = {watchlist:'Watchlist', snipes:'Price snipe alerts', retainers:'Retainers', alerts:'Alerts', inbox:'Inbox', settings:'Settings', logs:'Runner logs', help:'Help & FAQ'};
const esc = value => String(value ?? '').replace(/[&<>"']/g, s => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[s]));
const icon = name => `<svg aria-hidden="true"><use href="/icons.svg#${name}"/></svg>`;
const count = x => Number(x).toLocaleString();
const gil = x => `${count(x)} <span class="unit">gil</span>`;
const noun = (n, word) => `${count(n)} ${word}${n===1?'':'s'}`;
const tick = b => b ? 'checked' : '';
const stamp = s => new Date(s*1000).toLocaleString();
const seconds = () => Math.floor(Date.now()/1000);
const primary = (action, text, glyph='plus') => `<button type="button" class="primary" data-act="${action}">${icon(glyph)}${text}</button>`;
const tool = (action, text, glyph, id='') => `<button type="button" class="icon" data-act="${action}" data-id="${id}" aria-label="${esc(text)}" title="${esc(text)}">${icon(glyph)}</button>`;
const outbound = (url,text) => `<a class="secondary" href="${esc(url)}" rel="noopener noreferrer" target="_blank">${esc(text)} ${icon('external')}</a>`;
const trustedLink = url => typeof url==='string' && url.startsWith(repo+'/') && !/[\\\s]/.test(url);
const watch = id => state.watches.find(x=>x.item===id);
const snipe = id => state.snipes.find(x=>x.id===id);
const openSnipes=new Set();
let snipeQuery='';
const worlds = () => state.worlds.filter(w=>state.retainers.some(r=>r.world===w.id));
const fields = names => names.join('\n');
const pageName = () => Object.hasOwn(pages,location.hash.slice(1)) ? location.hash.slice(1) : 'watchlist';

let state, page = pageName(), request = 0, ready=false, locked=false, quit=false;
let events, eventTimer, syncing, queued=false, notificationDraft;
let query='', filter='all', worldFilter=0, selected, lookup=0, searchTimer, results=[], active=-1, toastTimer;
const expanded = new Set();
function timeAgo(t) {
  if (!t) return 'Unknown';
  const s=Math.max(0,seconds()-t);
  if (s<60) return 'Just now';
  if (s<3600) return Math.floor(s/60)+'m ago';
  if (s<86400) return Math.floor(s/3600)+'h ago';
  return Math.floor(s/86400)+'d ago';
}
function age(t,label='') {
  return t ? `<time title="${esc(label+stamp(t))}" datetime="${new Date(t*1000).toISOString()}" data-at="${t}">${timeAgo(t)}</time>` : 'Unknown';
}
function notice(message) {
  const toast=$('#toast');
  toast.textContent=message;
  if (toast.parentNode!==(modal.open?modal:document.body)) (modal.open?modal:document.body).append(toast);
  toast.hidden=false;
  clearTimeout(toastTimer);
  toastTimer=setTimeout(()=>toast.hidden=true,3800);
}
function show(html, focus) {
  if ($('#toast').parentNode===modal) document.body.append($('#toast'));
  $('#toast').hidden=true;
  modal.innerHTML=html;
  if (!modal.open) modal.showModal();
  modal.scrollTop=0;
  $(focus || 'input, select, .primary',modal)?.focus();
}
modal.addEventListener('close',()=>{
  if (quit) return;
  if ($('#toast').parentNode===modal) document.body.append($('#toast'));
  modal.innerHTML='';
  lookup++;
  clearTimeout(searchTimer);
  deliverPopup();
});
function header(title, subtitle='', actions='') {
  return `<div class="page-head"><div><h1>${title}</h1><p>${subtitle}</p></div><div class="actions">${actions}</div></div>`;
}
function dialogHead(title, desc) {
  return `<div class="dialog-head"><h2 id="dialog-title">${title}</h2>${tool('close','Close','close')}</div><p>${desc}</p>`;
}
const inlineError = '<p class="error" role="alert" hidden></p>';
function fail(message, form) {
  const err = form && $('.error',form);
  if (!err?.isConnected) return notice(message);
  err.textContent=message;
  err.hidden=false;
  err.scrollIntoView({block:'nearest'});
}
function clearError(form) {
  const err=form && $('.error',form);
  if (err) err.hidden=true;
}
async function readJSON(path, postData) {
  const options={signal:AbortSignal.timeout(30000),cache:'no-store'};
  if (postData) Object.assign(options,{method:'POST',headers:{'Content-Type':'application/json','X-UwU':'1'},body:JSON.stringify(postData)});
  const res=await fetch('/api/'+path,options);
  const body=await res.json();
  if (!res.ok) throw new Error(body.error||'The local app could not complete that request.');
  return body;
}
// Events carry a hint only. Fetch at most one snapshot plus one catch-up
// request for a burst. A successful local edit supersedes any older snapshot.
function scheduleSync() {
  if (quit || document.hidden || eventTimer) return;
  eventTimer=setTimeout(()=>{eventTimer=null;sync();},100);
}
async function sync(force=false) {
  if (quit) return;
  if (!force && (locked || syncing)) {queued=true;return;}
  queued=false;
  const pending=fetchState(force);
  syncing=pending;
  try { await pending; }
  finally {
    if (pending===syncing) {
      syncing=null;
      if (queued && !locked) scheduleSync();
    }
  }
}
async function fetchState(force) {
  const serial=++request;
  try {
    const next=await readJSON('state');
    if (serial!==request || quit) return;
    for(const name of ['alerts','retainers','worlds','watches','markets','snipes','snipeMarkets','webhooks']) next[name] ||= [];
    next.news ||= {};
    next.news.notices ||= [];
    next.markets.forEach(m=>m.own ||= []);
    const old=state;
    state=next;
    collectAlerts(old,next);
    $('#offline').hidden=true;
    updateChrome();
    const changed=(...keys)=>keys.some(k=>JSON.stringify(old[k])!==JSON.stringify(next[k]));
    if(old && modal.open && (old.settings.perWatch!==next.settings.perWatch || changed('webhooks'))) watchWebhook();
    if (!ready||force) render();
    else if(page==='watchlist'&&changed('watches','retainers')&&!modal.open) {resetFilters();dashboard();}
    else if(page==='watchlist'&&$('#market-rows')&&changed('markets')) renderRows();
    else if(page==='retainers'&&changed('retainers')) retainers();
    else if(page==='snipes'&&changed('snipes','snipeMarkets')) renderSnipes();
    else if(page==='alerts'&&changed('alerts')) render();
    else if(page==='inbox'&&changed('news','checking')) render();
    else if(page==='logs') requestLogs();
    else if(page==='settings') {
      if(changed('webhooks')) webhookList();
      if(changed('settings')) {
        $('[name="autoCheck"]').checked=next.settings.autoCheck;
        deliveryMode();
      }
      if(changed('notifications','tones','toastAvailable')&&!notificationDraft) {
        const form=$('[data-form="notifications"]');
        if(form) form.outerHTML=notificationSettings();
      }
      statusSettings();
    }
  } catch(e) {
    if (serial!==request || quit) return;
    $('#offline').hidden=false;
    scannerStatus();
    if (!state) ui.innerHTML='<p class="loading">Waiting for UwU Alerts. Make sure the local app is running.</p>';
    if (force) notice('Saved. Waiting for the dashboard to reconnect.');
  }
}
async function save(path, data, message, form=null, opts={}) {
  if (locked) return;
  locked=true;
  request++;
  const buttons=form?$$('button[type="submit"]:enabled',form):[];
  for(const button of buttons) button.disabled=true;
  clearError(form);
  try {
    await readJSON(path,data);
    if (path==='quit') {
      quit=true;
      events?.close();
      clearTimeout(eventTimer);
      clearTimeout(popupTimer);
      modal.close();
      document.body.innerHTML='<main class="loading"><img width="60" src="/mark.svg" alt=""><h1>UwU Alerts stopped</h1><p>You can close this tab. Open the app again to resume monitoring.</p></main>';
      return;
    }
    if (!opts.keepDialog && modal.open && form && modal.contains(form)) modal.close();
    if(path==='notifications') {
      state.notifications=data;
      if (JSON.stringify(data)===JSON.stringify(notificationDraft)) notificationDraft=null;
      const status=$('#save-status');
      if (status && !notificationDraft) status.textContent='Saved';
    }
    if (opts.keep) {
      // Keep unrelated settings drafts and form focus intact.
      if (syncing) await syncing;
      locked=false;
    }
    await sync(!opts.keep);
    if (message) notice(message);
    return true;
  } catch(e) {
    fail(e.name==='TimeoutError'?'The request timed out. Please try again.':e.message,form);
  } finally {
    locked=false;
    if(queued) scheduleSync();
    for(const button of buttons) button.disabled=false;
  }
}

// Only alerts received after this tab's first snapshot are eligible. Native
// sounds and Windows notifications are handled by the app, never by a tab.
const pendingAlerts=new Map();
const popupKey='uwu-popup-history';
let popupItems=[], popupTimer, previewingPopup=false;
const alertKey=a=>a.at+'-'+a.id;
function collectAlerts(old,next) {
  if (!old) return;
  const previous=old.alerts[0]?.id || 0;
  for (const alert of next.alerts) {
    const key=alertKey(alert);
    if(alert.read || !next.notifications?.[alert.kind]?.dashboard) pendingAlerts.delete(key);
    else if (alert.id>previous) pendingAlerts.set(key,alert);
  }
  deliverPopup();
}
function deliverPopup() {
  if (quit || document.hidden || modal.open || !pendingAlerts.size) return;
  // Coordinate visible tabs on this localhost origin. Store only opaque
  // timestamp/ID pairs and cap them at the size of the local alert history.
  const claim=()=>{
    if (quit || document.hidden || modal.open || !pendingAlerts.size) return;
    let seen=[];
    try {
      const saved=JSON.parse(localStorage.getItem(popupKey));
      if (Array.isArray(saved)) seen=saved;
    } catch { /* A storage-disabled browser still gets per-tab deduplication. */ }
    const fresh=Array.from(pendingAlerts).filter(([id])=>!seen.includes(id));
    pendingAlerts.clear();
    if (!fresh.length) return;
    try { localStorage.setItem(popupKey,JSON.stringify([...seen,...fresh.map(([id])=>id)].slice(-200))); }
    catch { /* The in-memory list still works. */ }
    showPopup(fresh.map(([,alert])=>alert));
  };
  if(navigator.locks) navigator.locks.request(popupKey,claim).catch(claim);
  else claim();
}
function dismissPopup() {
  clearTimeout(popupTimer);
  popupItems=[];
  previewingPopup=false;
  const box=$('#market-popup');
  if(box) box.hidden=true;
}
function expirePopup() {
  clearTimeout(popupTimer);
  popupTimer=setTimeout(()=>{
    const box=$('#market-popup');
    if (!box || box.hidden) return;
    if (box.matches(':hover,:focus-within')) expirePopup();
    else dismissPopup();
  },10000);
}
function showPopup(items, preview=false) {
  const box=$('#market-popup');
  if (!box) return;
  if (preview || previewingPopup) popupItems=[];
  previewingPopup=preview;
  popupItems=items.concat(popupItems).sort((a,b)=>b.id-a.id).slice(0,200);
  const first=popupItems[0];
  const price=first.kind==='price';
  const total=popupItems.length;
  box.dataset.kind=first.kind;
  box.dataset.preview=String(preview);
  box.hidden=false;
  $('#popup-copy').innerHTML=`
    <span class="stamp ${price?'good':'bad'}">${icon(price?'ticket':'drop')}</span>
    <div><small>${preview?'Preview':total>1?count(total)+' new alerts':'New alert'}</small>
      <h3>${esc(first.title)}</h3>
      <p>${esc(first.body)}</p>
      ${total>1?`<small>+ ${count(total-1)} more in Alerts</small>`:''}
    </div>`;
  $('[data-act="show-alerts"]',box).hidden=preview;
  expirePopup();
}

function updateChrome() {
  $$('header a[href^="#"]:not(.brand)').forEach(el=>{
    if (el.hash==='#'+page) el.setAttribute('aria-current','page');
    else el.removeAttribute('aria-current');
  });
  document.title=pages[page]+' · UwU Alerts Local';
  $('#alert-dot').hidden=!state.alerts.some(a=>!a.read);
  let unread=false;
  try {
    for(const item of state.news.notices) {
      const key='uwu-notice-'+item.id;
      if(page==='inbox') localStorage.setItem(key,'read');
      if(!localStorage.getItem(key)) unread=true;
    }
  } catch { /* The inbox also works with local storage disabled. */ }
  $('#news-dot').hidden=!unread;
  $('#version').textContent='UwU Alerts · '+state.version;
  scannerStatus();
  const n=state.news;
  const banner=$('#announcement');
  const html=(state.storageError?`<aside class="error">${esc(state.storageError)}</aside>`:'') + (n.latest && trustedLink(n.url) && page!=='settings' && page!=='inbox'
      ? `<aside>UwU Alerts ${esc(n.latest)} is available. ${outbound(n.url,'View release')}</aside>`:'');
  if (banner.innerHTML!==html) banner.innerHTML=html;
}
function render() {
  ready=true;
  updateChrome();
  if (page==='watchlist') dashboard();
  if (page==='snipes') snipes();
  if (page==='retainers') retainers();
  if (page==='alerts') alerts();
  if (page==='inbox') inbox();
  if (page==='settings') settings();
  if (page==='logs') runnerPage();
  if (page==='help') renderHelp(ui,header,icon);
}
const intro = step => `<div class="steps"><span class="current"><b>${step===1?'1':icon('check')}</b>Retainers</span><i></i><span class="${step===2?'current':''}"><b>2</b>Watchlist</span></div>`;
const hero = content => `<div class="welcome"><section class="setup"><div class="art"></div><div class="setup-content">${content}</div></section>
  <p class="privacy">${icon('lock')}Your retainers and watchlist are stored on this PC.</p></div>`;
function worldOptions(id, all=false) {
  return (all?worlds():state.worlds).map(w=>`<option value="${w.id}" ${id===w.id?'selected':''}>${esc(w.name)} · ${esc(w.dc)}${all?'':' ('+esc(w.region)+')'}</option>`).join('');
}
function retainerForm(id=0, first=false) {
  const names=state.retainers.filter(r=>r.world===id).map(r=>r.name);
  return `<form data-form="retainers" data-id="${id}">
    <label for="world">World</label>
    <div class="field">${icon('globe')}<select required name="world" id="world" ${id?'disabled':''}>
      <option value="">Select your world</option>${worldOptions(id)}</select>${icon('down')}</div>
    <label for="names">Retainer names</label>
    <textarea id="names" name="names" rows="3" maxlength="1500" aria-describedby="name-help" required placeholder="Enter retainer names">${esc(fields(names))}</textarea>
    <p id="name-help" class="hint">One name per line, or separate names with commas.</p>
    ${inlineError}
    <div class="actions end">${id?`<button type="button" data-act="remove-world" data-id="${id}" class="link danger">Remove world</button>`:''}
    <button class="primary" type="submit">${first?'Continue '+icon('right'):'Save retainers'}</button></div>
  </form>`;
}
function dashboard() {
  if (!state.retainers.length) {
    ui.innerHTML=hero(`${intro(1)}<h1>Add your retainers</h1><p>Choose your world and enter your retainers’ names exactly as they appear in game.</p>${retainerForm(0,true)}
      <a class="link" href="#snipes">Price snipe alerts without retainers ${icon('right')}</a>`);
    return;
  }
  if (!state.watches.length) {
    ui.innerHTML=hero(`${intro(2)}<h1>Choose your first item</h1><p>We’ll check this item for all ${noun(state.retainers.length,'retainer')} across ${noun(worlds().length,'world')}.</p>
      <div class="roster">${worlds().map(w=>`<div>${icon('globe')}<div><strong>${esc(w.name)} · ${esc(w.dc)}</strong><p>${esc(state.retainers.filter(r=>r.world===w.id).map(r=>r.name).join(', '))}</p></div></div>`).join('')}</div>
      ${primary('add-watch','Add an item')} <a class="link" href="#retainers">Manage retainers</a>`);
    return;
  }
  ui.innerHTML=header('Watchlist',`${noun(state.watches.length,'item')} · ${noun(state.retainers.length,'retainer')} across ${noun(worlds().length,'world')}`,
    tool('refresh','Refresh market prices','refresh') + primary('add-watch','Add item'))+
    `<div class="panel market"><div class="filters">
      <div class="tabs" role="group" aria-label="Filter watchlist">${[['all','All items'],['undercut','Undercut'],['price','Target met'],['paused','Paused']].map(([k,v])=>`<button data-act="filter" data-id="${k}" aria-pressed="${filter===k}">${v}</button>`).join('')}</div>
      <div class="field">${icon('search')}<input type="search" id="filter" value="${esc(query)}" placeholder="Find an item" aria-label="Find an item"></div>
      ${worlds().length>1?`<div class="field"><select aria-label="Filter world" id="world-filter"><option value="0">All worlds</option>${worldOptions(worldFilter,true)}</select>${icon('down')}</div>`:''}
    </div><div id="market-rows"></div></div><p class="hint">Prices are per unit. Only cheaper listings from other retainers count toward the totals ahead of you. Upload times come from Universalis.</p>`;
  renderRows();
}
const chosenListings = new Map();
const stackID = o => JSON.stringify([o.name,o.price,o.quantity,o.hq]);
const priceBadge = value => `<span class="own-price">${icon('coins')}<span>${gil(value)}</span></span>`;
function selectedListing(key, own) {
  const saved=chosenListings.get(key);
  if(saved) {
    if(own[saved.index] && stackID(own[saved.index])===saved.id) return own[saved.index];
    const previous=own.find(o=>stackID(o)===saved.id);
    if(previous) return previous;
    chosenListings.delete(key);
  }
  return own.find(o=>o.undercut) || own[0];
}
function aheadSummary(m, o) {
  if (!o) return '—';
  if (!Array.isArray(m.ahead)) return '<span class="muted">Pending</span>';
  return `<strong>${noun(o.aheadRetainers,'retainer')}</strong><small>${noun(o.aheadUnits,'unit')}</small>`;
}
function ownStack(o, active, key, i, selectable) {
  const diff=o.competitor ? o.price-o.competitor : null;
  const position=diff===null?'No rival listings':diff>0?'Undercut by '+gil(diff):diff===0?'Tied for lowest':'Lowest price';
  const contents=`<span class="stack-name"><strong>${esc(o.name)}</strong><small>${o.hq?'HQ':'NQ'} × ${count(o.quantity)}</small></span>
    ${priceBadge(o.price)}
    <span class="stack-gap ${diff===null?'muted':diff>0?'bad':'good'}">${position}</span>`;
  if(!selectable) return `<div class="own-stack">${contents}</div>`;
  return `<button type="button" class="own-stack" data-act="pick-listing" data-id="${key}-${i}" aria-pressed="${o===active}" aria-controls="ahead-${key}">${contents}</button>`;
}
function aheadTable(m, o, key) {
  if (!Array.isArray(m.ahead)) return '<p>Waiting for the next market check to load rival listings.</p>';
  if (!o.aheadCount) return `<div class="no-rivals">${icon('check')}<span><strong>No retainers ahead</strong>
    <small>No rival listings below ${gil(o.price)}. Ties are excluded.</small></span></div>`;
  return `<div class="ahead-title"><h3>${noun(o.aheadRetainers,'retainer')} ahead</h3>
      <span>${noun(o.aheadCount,'listing')} <b>·</b> <strong>${noun(o.aheadUnits,'unit')}</strong></span></div>
    <div class="ahead-scroll" id="list-${key}">
      <table class="ahead-table" aria-label="Rival listings below ${count(o.price)} gil for ${esc(o.name)}">
        <thead><tr><th scope="col">Retainer</th><th scope="col">Unit price</th><th scope="col">Quantity</th><th scope="col">Below yours</th></tr></thead>
        <tbody>${m.ahead.slice(0,o.aheadCount).map(r=>`<tr>
          <td>${esc(r.retainer)} <span class="quality-tag">${r.hq?'HQ':'NQ'}</span></td>
          <td><strong>${gil(r.price)}</strong></td><td>${count(r.quantity)}</td><td>${gil(o.price-r.price)}</td>
        </tr>`).join('')}</tbody>
      </table>
    </div>`;
}
function marketDetails(m,item,world,key,current) {
  const multiple=m.own.length>1;
  const empty=item.paused?'Monitoring is paused.':!m.checked?'Waiting for market data.':'No matching retainer listings in the latest market data.';
  return `${current?`<div class="positions">
      <section class="mine">
        <h3>${multiple?'Your listings':'Your listing'}</h3>
        ${multiple?'<small>Select a listing to compare prices.</small>':''}
        <div class="own-scroll" id="own-${key}">${m.own.map((o,i)=>ownStack(o,current,key,i,multiple)).join('')}</div>
      </section>
      <section class="ahead" id="ahead-${key}">${aheadTable(m,current,key)}</section>
    </div>`:`<p>${empty}</p>`}
    ${item.target&&m.checked?`<p>${noun(m.units||0,'unit')} matching your price and stack rules${m.offer?' · from '+gil(m.offer)+' each':''}.</p>`:''}
    <small>Last checked ${m.checked?esc(stamp(m.checked)):'—'} · ${esc(world.name)} · Item ${item.item}</small>`;
}
function marketRow(item, world, market) {
  const m=market || {own:[]}, key=item.item+'-'+world.id;
  const own=m.own, cut=own.filter(o=>o.undercut).length;
  const failed=m.error && !item.paused;
  if (filter==='paused' && !item.paused ||
      filter==='undercut' && (!cut||item.paused||failed) ||
      filter==='price' && (!m.priceHit||item.paused||failed)) return '';
  const open=expanded.has(key);
  const current=selectedListing(key,own);
  let status = item.paused?'Paused':failed?'Check failed':!m.checked?'Checking…':!item.undercut?'Price only':!own.length?'No listing seen':cut?cut+' undercut':'Competitive';
  const kind = item.paused?'':failed?'warn':!item.undercut||!own.length?'':cut?'bad':'good';
  return `<div class="market-row ${item.paused?'paused':''}">
    <button class="item-name" data-act="expand" data-id="${key}" aria-expanded="${open}" aria-controls="d-${key}">${icon('down')}<span><strong>${esc(item.name)}</strong><small>${esc(world.name)} · ${item.quality==='any'?'Any quality':esc(item.quality.toUpperCase())}</small></span></button>
    <div data-label="Status"><span class="pill ${kind}">${status}</span></div>
    <div data-label="Your price">${current?priceBadge(current.price):'—'}${own.length>1?`<small>${esc(current.name)} · +${count(own.length-1)}</small>`:''}</div>
    <div data-label="Best rival">${m.lowest?gil(m.lowest):'—'}</div>
    <div data-label="Ahead of you" class="ahead-summary">${aheadSummary(m,current)}</div>
    <div data-label="Price target" class="${m.priceHit&&!item.paused&&!failed?'good':''}">${item.target?gil(item.target):'—'}${m.priceHit&&!item.paused&&!failed?' · Met':''}${item.target&&item.minimum>1?`<small>${count(item.minimum)} ${item.combined?'combined':'per stack'}</small>`:''}</div>
    <div data-label="Last upload" class="muted">${m.uploaded?age(m.uploaded):'—'}</div>
    <div class="actions">${tool('pause',(item.paused?'Resume ':'Pause ')+item.name,item.paused?'play':'pause',item.item)}${tool('edit-watch','Edit '+item.name,'edit',item.item)}</div>
    ${failed?`<div class="error">${esc(m.error)}${m.checked?' · Showing previous data.':''}</div>`:''}
    <div class="detail" id="d-${key}" ${open?'':'hidden'}>
      ${open?marketDetails(m,item,world,key,current):''}
    </div>
  </div>`;
}
function renderRows(reselected='') {
  const box=$('#market-rows');
  const focused=box.contains(document.activeElement)?document.activeElement:null;
  const scrolled=$$('.own-scroll,.ahead-scroll',box).filter(el=>el.scrollTop && el.id!=='list-'+reselected)
    .map(({id,scrollTop})=>({id,scrollTop}));
  const entries=new Map(state.markets.map(m=>[m.item+'-'+m.world,m]));
  const showing=worlds().filter(w=>!worldFilter || worldFilter===w.id);
  const rows=state.watches.filter(w=>(w.name+' '+w.item).toLowerCase().includes(query.trim().toLowerCase()))
    .map(w=>showing.map(world=>marketRow(w,world,entries.get(w.item+'-'+world.id))).join('')).join('');
  box.innerHTML=rows?`<div class="market-row labels"><span>Item / World</span><span>Status</span><span>Your price</span><span>Best rival</span><span>Ahead of you</span><span>Price target</span><span>Last upload</span></div>${rows}`
    :'<div class="blank"><h3>No matching items</h3><button class="link" data-act="reset-filter">Clear filters</button></div>';
  for(const old of scrolled) {
    const el=document.getElementById(old.id);
    if(el) el.scrollTop=old.scrollTop;
  }
  if(focused?.dataset.act) $(`[data-act="${focused.dataset.act}"][data-id="${focused.dataset.id}"]`,box)?.focus({preventScroll:true});
}
const scopes={world:'World', dc:'Data center', region:'Region'};
function scopeName(world,scope) {
  return scope==='world'?world.name:world[scope];
}
function snipeWorlds(s) {
  const targets=new Set(s.targets);
  return state.worlds.filter(w=>targets.has(scopeName(w,s.scope)));
}
function snipes() {
  ui.innerHTML=header('Price snipe alerts','Find offers across worlds, data centers or regions. No retainer required.',
    tool('refresh','Refresh market prices','refresh')+primary('add-snipe','Add snipe'))+
    `<div class="panel snipe-list">
      <div class="filters"><div id="snipe-summary"></div>
        <div class="field">${icon('search')}<input type="search" aria-label="Find a price snipe" id="snipe-filter" value="${esc(snipeQuery)}" placeholder="Find item or world"></div>
      </div>
      <div id="snipe-rows"></div>
    </div>
    <p class="hint">Prices are per unit. Each world must meet your quantity rule on its own. Upload times reflect updates shared with Universalis.</p>`;
  renderSnipes();
}
function snipeRow(s,rows) {
  const open=openSnipes.has(s.id);
  const hit=rows.filter(m=>m.priceHit && !m.error);
  const best=hit[0], checked=rows.filter(m=>m.checked && !m.error).length;
  const errors=rows.filter(m=>m.error).length;
  const badge=s.paused?'Paused':best?count(hit.length)+(hit.length===1?' match':' matches'):
    errors?'Check failed':checked===rows.length?'Watching':'Checking…';
  const name=s.targets.slice(0,3).join(', ')+(s.targets.length>3?' +'+(s.targets.length-3):'');
  const details=!open || s.paused?'':rows.map(m=>`<tr>
    <th scope="row">${esc(m.world.name)}<small>${esc(m.world.dc)}</small></th>
    <td>${m.error?'Check failed':!m.checked?'Checking…':m.priceHit?'<span class="pill good">Target met</span>':m.units?'Low quantity':'No match'}</td>
    <td>${m.error||!m.offer?'—':gil(m.offer)}</td>
    <td>${m.error||!m.checked?'—':count(m.units||0)}</td>
    <td>${m.error||!m.lowest?'—':gil(m.lowest)}</td>
    <td>${m.uploaded?age(m.uploaded):'—'}</td>
    <td>${m.checked?age(m.checked):'—'}</td>
  </tr>${m.error?`<tr><td class="warn" colspan="7">${esc(m.error)}</td></tr>`:''}`).join('');
  return `<section class="snipe">
    <div class="snipe-line">
      <button class="item-name" data-act="expand-snipe" data-id="${s.id}" aria-expanded="${open}" aria-controls="snipe-${s.id}">
        ${icon('down')}<span><strong>${esc(s.name)}</strong>
        <small>${s.quality==='any'?'Any quality':esc(s.quality.toUpperCase())} · ${noun(rows.length,'world')}</small></span>
      </button>
      <div class="snipe-limit"><strong>≤ ${gil(s.target)}</strong><small>${noun(s.minimum,'unit')} ${s.combined?'combined':'per stack'}</small></div>
      <div class="snipe-location">${esc(name)}<small>${scopes[s.scope]}</small></div>
      <div class="snipe-best">${best?`<strong class="good">${gil(best.offer)} · ${esc(best.world.name)}</strong><small>${noun(best.units,'matching unit')} · ${age(best.uploaded)}</small>`:
      s.paused?'—':`<span class="muted">${checked} of ${rows.length} checked</span>`}</div>
      <div><span class="pill ${best?'good':!s.paused&&errors?'warn':''}">${badge}</span></div>
      <div class="actions">
        ${tool('pause-snipe',(s.paused?'Resume ':'Pause ')+s.name+' snipe',s.paused?'play':'pause',s.id)}
        ${tool('edit-snipe','Edit '+s.name+' snipe','edit',s.id)}
      </div>
    </div>
    <div class="snipe-results" id="snipe-${s.id}" ${open?'':'hidden'}>
      <small>${scopes[s.scope]} · ${esc(s.targets.join(', '))}</small>
      ${s.paused?'<p>Resume this snipe to check prices.</p>':`
      <div class="result-scroll" id="results-${s.id}" tabindex="0" role="region" aria-label="World results for ${esc(s.name)}">
        <table>
          <thead><tr><th>World</th><th>Status</th><th>Best offer</th><th>Matched units</th><th>Lowest price</th><th>Last upload</th><th>Last check</th></tr></thead>
          <tbody>${details}</tbody>
        </table>
      </div>`}
    </div>
  </section>`;
}
function renderSnipes() {
  const box=$('#snipe-rows');
  if(!box) return;
  const focused=box.contains(document.activeElement)?document.activeElement:null;
  const positions=$$('.result-scroll',box).filter(el=>el.scrollTop||el.scrollLeft)
    .map(({id,scrollTop,scrollLeft})=>({id,scrollTop,scrollLeft}));
  const q=snipeQuery.trim().toLowerCase();
  const index=new Map(state.snipeMarkets.map(m=>[m.id+'-'+m.world,m]));
  const priority=m=>m.error?4:!m.checked?3:m.priceHit?0:m.offer?1:2;
  let hits=0;
  const html=state.snipes.map(s=>{
    const rows=snipeWorlds(s).map(world=>({
      ...(!s.paused && index.get(s.id+'-'+world.id)),world
    })).sort((a,b)=>priority(a)-priority(b) ||
      (a.offer||a.lowest||Infinity)-(b.offer||b.lowest||Infinity) ||
      a.world.name.localeCompare(b.world.name));
    if(rows.some(m=>m.priceHit&&!m.error)) hits++;
    const match=(s.name+' '+s.item).toLowerCase().includes(q) ||
      rows.some(({world:w})=>[w.name,w.dc,w.region].some(n=>n.toLowerCase().includes(q)));
    return match?snipeRow(s,rows):'';
  }).join('');
  $('#snipe-summary').textContent=noun(state.snipes.length,'snipe')+' · '+hits+' with matches';
  $('.snipe-list .filters').hidden=!state.snipes.length;
  box.innerHTML=html?`<div class="snipe-line labels"><span>Item</span><span>Price target</span><span>Markets</span><span>Best match</span><span>Status</span></div>${html}`:
    state.snipes.length?'<div class="blank"><h3>No matching snipes</h3><button class="link" data-act="reset-snipes">Clear search</button></div>':
    `<div class="blank">${icon('ticket')}<h2>Set your first price target</h2><p>Choose an item, a price and where to look. We’ll alert you when enough units are available on a single world.</p>
      ${primary('add-snipe','Choose an item','search')}</div>`;
  for(const old of positions) {
    const region=document.getElementById(old.id);
    if(region) region.scrollTo(old.scrollLeft,old.scrollTop);
  }
  if(focused?.id) document.getElementById(focused.id)?.focus({preventScroll:true});
  if(focused?.dataset.act) $(`[data-act="${focused.dataset.act}"][data-id="${focused.dataset.id}"]`,box)?.focus({preventScroll:true});
}

function retainers() {
  ui.innerHTML=header('Retainers','Your watchlist uses these worlds. Price snipe alerts have their own targets.',primary('add-world','Add retainers'))+
    (worlds().length?`<div class="worlds">${worlds().map(w=>`
      <section class="panel"><div class="row"><div><h2>${esc(w.name)}</h2><p>${esc(w.dc)} · ${esc(w.region)}</p></div>
      ${tool('edit-world','Edit retainers on '+w.name,'edit',w.id)}</div>
      <ul>${state.retainers.filter(r=>r.world===w.id).map(r=>`<li>${icon('users')}${esc(r.name)}</li>`).join('')}</ul>
      </section>`).join('')}</div>`:
      blank('users','No retainers yet','Add a world and the retainers who sell there to start monitoring.'));
}
function blank(glyph,title,body) {
  return `<div class="blank panel">${icon(glyph)}<h2>${title}</h2><p>${body}</p></div>`;
}
function alerts() {
  const unread=state.alerts.filter(a=>!a.read).length;
  ui.innerHTML=header('Alerts',unread?count(unread)+' unread':'Undercuts and price targets from your watchlist and price snipes.',
    unread?primary('read','Mark all as read','check'):'')+
    (state.alerts.length?`<div class="panel feed">${state.alerts.map(a=>`
      <article class="${a.read?'':'unread'}"><span class="stamp ${a.kind==='price'?'good':'bad'}">${icon(a.kind==='price'?'ticket':'drop')}</span>
      <div><h3>${esc(a.title)}</h3><p>${esc(a.body)}</p></div>${age(a.at)}</article>`).join('')}</div>`:
      blank('bell','No alerts yet','When a rival undercuts you or an item meets your target, it will appear here.'));
}
function checkButton() {
  return `<button type="button" class="secondary" data-act="updates" ${state.checking?'disabled':''}>${icon('refresh')}${state.checking?'Checking…':'Check now'}</button>`;
}
function inbox() {
  const news=state.news;
  ui.innerHTML=header('Inbox','Release updates and announcements from the project maintainers.',checkButton())+
    (news.error?`<p class="error">${esc(news.error)}</p>`:'')+
    `<div class="panel feed">${news.latest && trustedLink(news.url)?`<article><span class="stamp">${icon('refresh')}</span><div>
    <h3>UwU Alerts ${esc(news.latest)} is available</h3>${outbound(news.url,'View on GitHub')}</div></article>`:''}
    ${news.notices.map(n=>`<article><span class="stamp">${icon('mail')}</span><div><h3>${esc(n.title)}</h3><p>${esc(n.body)}</p>
    ${trustedLink(n.url)?outbound(n.url,'Learn more'):''}</div><small>${esc(n.date)}</small></article>`).join('')}</div>`+
    (!news.latest&&!news.notices.length?blank('mail','No messages yet','Project news will appear here when it’s available.'):'')+
    `<p class="hint">${news.checked?'Last checked '+esc(stamp(news.checked)):'Updates haven’t been checked yet.'}</p>`;
}
function checkbox(name,text,checked) {
  return `<label class="choice"><input type="checkbox" name="${name}" ${tick(checked)}>${text}</label>`;
}
const alertKinds={undercut:'Undercut',price:'Price target'};
function notificationSettings() {
  const defaultKind={sound:true,tone:'bubbles',toast:false,dashboard:true};
  const settings=notificationDraft || state.notifications || {undercut:defaultKind,price:defaultKind,volume:55};
  const groups=new Map();
  for(const t of state.tones || []) {
    if(!groups.has(t.group)) groups.set(t.group,[]);
    groups.get(t.group).push(t);
  }
  const channels=(kind,title)=>{
    const rule=settings[kind];
    const toggle=(channel,label,disabled=false)=>`<label class="choice"><input type="checkbox" name="${kind}-${channel}" ${tick(rule[channel])} ${disabled?'disabled':''} aria-label="${title} · ${label}">${label}</label>`;
    const options=Array.from(groups,([name,tones])=>`<optgroup label="${esc(name)}">${tones.map(t=>`<option value="${esc(t.id)}" ${t.id===rule.tone?'selected':''}>${esc(t.name)}</option>`).join('')}</optgroup>`).join('');
    return `<fieldset class="channel" aria-labelledby="${kind}-label">
      <div class="row">
        <h3 id="${kind}-label"><span class="stamp ${kind==='price'?'good':'bad'}">${icon(kind==='price'?'ticket':'drop')}</span>${title} alerts</h3>
        <button type="button" class="link" data-act="test-alert" data-kind="${kind}" aria-label="Test ${title.toLowerCase()} alert">${icon('bell')}Test alert</button>
      </div>
      <div class="channels">
        ${toggle('sound','Sound')}
        ${toggle('toast','Windows toast',!state.toastAvailable)}
        ${toggle('dashboard','Dashboard popup')}
      </div>
      <label for="${kind}-tone">Alert sound</label>
      <div class="tone">
        <div class="field">${icon('sound')}<select id="${kind}-tone" name="${kind}-tone" aria-label="${title} alert sound" required>${options}</select>${icon('down')}</div>
        <button type="button" data-act="preview" data-kind="${kind}" class="secondary" aria-label="Preview ${title.toLowerCase()} sound">${icon('play')}Preview</button>
      </div>
    </fieldset>`;
  };
  return `<form data-form="notifications" class="panel notifications">
    <div class="sound-head">
      <div><h2>Local notifications</h2>
        <p>Choose from ${state.tones.length} sounds or keep it quiet. You can always review your <a href="#alerts">alert history</a>.</p>
      </div>
      <div class="volume">
        <label for="volume">Sound volume</label><output id="volume-value" for="volume">${settings.volume}%</output>
        <input id="volume" name="volume" type="range" min="0" max="100" step="1" value="${settings.volume}" aria-valuetext="${settings.volume} percent">
      </div>
    </div>
    <div class="channel-grid">${Object.entries(alertKinds).map(([k,v])=>channels(k,v)).join('')}</div>
    ${inlineError}
    <p class="error" id="notification-error" role="status" hidden></p>
    <div class="sound-footer">
      <p class="hint">${state.toastAvailable?'Sounds and Windows notifications work while the app runs in the tray.':'Windows notifications are unavailable. Start the app with the tray icon to enable them.'} Tests use your current selections and skip Discord.</p>
      <div class="actions">
        <small id="save-status" role="status">${notificationDraft?'Unsaved changes':''}</small>
        <button type="submit" class="primary">Save notifications</button>
      </div>
    </div>
  </form>`;
}
function notificationValues(form) {
  const els=form.elements;
  const values={volume:Number(els.volume.value)};
  for(const kind of Object.keys(alertKinds)) {
    values[kind]={
      sound:els[kind+'-sound'].checked,
      tone:els[kind+'-tone'].value,
      toast:els[kind+'-toast'].checked,
      dashboard:els[kind+'-dashboard'].checked
    };
  }
  return values;
}
async function testNotification(button) {
  const {form,dataset:{act,kind}}=button;
  clearError(form);
  const settings=notificationValues(form);
  const rule=settings[kind];
  const all=act==='test-alert';
  const toast=all && rule.toast && state.toastAvailable;
  const dashboard=all && rule.dashboard;
  const tone=(!all || rule.sound) && settings.volume>0 ? rule.tone : '';
  if(!tone && !toast && !dashboard) {
    return fail(!settings.volume && (!all || rule.sound)?'Increase the sound volume to hear a preview.':'Enable a notification for this alert type to test it.',form);
  }
  if(dashboard) {
    showPopup([{id:0,kind,title:alertKinds[kind]+' alert',body:kind==='price'?
      'A watched item meets your target price.':'A rival listed a watched item below your price.'}],true);
  }
  if(!tone && !toast) return;
  button.disabled=true;
  try {
    await readJSON('preview',{tone,volume:settings.volume,toast});
    if (form.isConnected && !dashboard && toast) notice('Test sent to Windows');
  } catch(e) {
    if(form.isConnected) fail(e.message,form);
  } finally {
    button.disabled=false;
  }
}

function deliveryMode() {
  const group=$('#watch-delivery-mode');
  if(!group) return;
  const perWatch=state.settings.perWatch;
  $('input[value="global"]',group).checked=!perWatch;
  $('input[value="per-watch"]',group).checked=!!perWatch;
  $('#delivery-help').textContent=perWatch?
    'Choose one channel for each watch. Leave it blank to skip Discord for that item. Price snipes still use all channels with price alerts enabled.':
    'Each watch sends alerts to every channel with the matching alert type enabled.';
  $('#delivery-watchlist').hidden=!perWatch;
}
function watchWebhook() {
  const slot=$('#watch-delivery');
  if(!slot) return;
  const form=slot.form;
  const sniping=form.dataset.form==='snipe';
  slot.hidden=slot.disabled=sniping||!state.settings.perWatch;
  if(!state.settings.perWatch) {
    slot.replaceChildren();
    return;
  }
  if(sniping) return;
  const prior=$('#watch-webhook');
  const current=prior?Number(prior.value):watch(Number(form.dataset.id))?.webhookId;
  const focused=prior && document.activeElement===prior;
  slot.innerHTML=`<label for="watch-webhook">Discord webhook <span class="hint">Optional</span></label>
    <div class="field">${icon('chat')}<select id="watch-webhook" name="webhookId" aria-describedby="watch-webhook-help">
      <option value="">No Discord notification</option>
      ${state.webhooks.map(h=>`<option value="${h.id}" ${h.id===current?'selected':''}>${esc(h.name)}</option>`).join('')}
    </select>${icon('down')}</div>
    <p class="hint" id="watch-webhook-help" role="status"></p>`;
  watchWebhookHint();
  if(focused) $('#watch-webhook').focus({preventScroll:true});
}
function watchWebhookHint() {
  const select=$('#watch-webhook');
  if(!select) return;
  const h=state.webhooks.find(h=>h.id===Number(select.value));
  const {undercut,price}=select.form.elements;
  const matches=h && ((h.sendUndercut && undercut.checked) || (h.sendPrice && price.checked));
  const hint=$('#watch-webhook-help');
  hint.classList.toggle('warn',!!h&&!matches);
  hint.textContent=!state.webhooks.length?'Add a webhook in Settings to send alerts to Discord.':
    !h?'Leave blank to keep alerts on this PC.':
    !h.sendUndercut&&!h.sendPrice?'This webhook is muted. Enable alerts for it in Settings.':
    !matches?'This channel has none of the selected alert types enabled.':
    h.sendUndercut&&h.sendPrice?'This channel accepts undercut and price alerts.':
    h.sendUndercut?'This channel accepts undercut alerts only.':'This channel accepts price alerts only.';
}
function webhookList() {
  const container=$('#webhook-list');
  if (!container) return;
  const focused=container.contains(document.activeElement)?document.activeElement:null;
  const hooks=state.webhooks;
  $('#hook-count').textContent=hooks.length?count(hooks.length):'Optional';
  container.innerHTML=hooks.length?hooks.map(hook=>{
    const name=esc(hook.name);
    return `<li>
      <div class="hook-row">
        <div class="hook-info">
          <h3>${name}</h3>
          <div class="hook-types">
            ${hook.sendUndercut?`<span class="pill bad">${icon('drop')}Undercuts</span>`:''}
            ${hook.sendPrice?`<span class="pill good">${icon('ticket')}Price alerts</span>`:''}
            ${!hook.sendUndercut&&!hook.sendPrice?'<span class="pill">Muted</span>':''}
          </div>
        </div>
        <div class="hook-actions">
          <button type="button" class="secondary" data-act="test-hook" data-id="${hook.id}" aria-label="Send test notification to ${name}">${icon('chat')}Send test notification</button>
          ${tool('edit-hook','Edit '+hook.name,'edit',hook.id)}
          ${tool('remove-hook','Remove '+hook.name,'trash',hook.id)}
        </div>
      </div>
      ${hook.error?`<p class="error" role="status">${esc(hook.error)}</p>`:''}
    </li>`;
  }).join(''):`<li class="hook-empty">${icon('chat')}<div><h3>No webhooks yet</h3>
    <p class="hint">In Discord, go to Server Settings → Integrations → Webhooks. Create a webhook, choose a channel and copy the URL.</p></div></li>`;
  if(focused?.dataset.act) {
    const btn=$(`[data-act="${focused.dataset.act}"][data-id="${focused.dataset.id}"]`,container);
    (btn||$('[data-act="add-hook"]')).focus({preventScroll:true});
  }
}
function editWebhook(id) {
  const hook=state.webhooks.find(h=>h.id===id);
  if (id && !hook) return notice('This webhook was removed. Choose another one.');
  show(`<form data-form="webhook" data-id="${id}" autocomplete="off">
    ${dialogHead(id?'Edit Discord webhook':'Add Discord webhook','Name this destination and choose which alerts to send. Anyone in the channel can see alert details, including retainer names.')}
    <label for="hook-name">Webhook name</label>
    <input required id="hook-name" type="text" name="name" placeholder="e.g. Crafting supplies" value="${esc(hook?.name)}" autocomplete="off">
    <label for="hook">Webhook URL${id?' <span class="hint">· Optional replacement</span>':''}</label>
    <input type="password" name="hook" id="hook" aria-describedby="hook-help" autocomplete="off" spellcheck="false" placeholder="${id?'Leave blank to keep the saved URL':'Paste your Discord webhook URL'}" ${id?'':'required'}>
    <p id="hook-help" class="hint">Copy the URL from Discord’s Server Settings → Integrations → Webhooks. Keep this URL private.</p>
    <fieldset class="hook-prefs"><legend>Send to this channel</legend>
      <div class="checks">${checkbox('sendUndercut','Undercut alerts',hook?.sendUndercut??true)}${checkbox('sendPrice','Price alerts',hook?.sendPrice??true)}</div>
      <p class="hint">Price alerts include price snipes. Turn both options off to mute this webhook.</p>
    </fieldset>
    ${inlineError}
    <div class="actions end hook-save"><button class="secondary" type="button" data-act="close">Cancel</button>
      <button class="primary" type="submit">Save webhook</button>
      <button class="secondary" type="submit" value="test">Save &amp; test</button>
    </div>
  </form>`,'#hook-name');
}
function confirmWebhook(id,testing,justSaved=false) {
  const hook=state.webhooks.find(h=>h.id===id);
  if (!hook) return notice('This webhook was removed.');
  const label=esc(hook.name);
  const title=justSaved?'Webhook saved. Send a test?':testing?'Send a test to Discord?':'Remove webhook?';
  const desc=testing?
    `This posts a single test message to the channel for <strong>${label}</strong>, even if alerts are muted. Channel members can see it. No retainer or price details are included.`:
    `Remove <strong>${label}</strong> from this PC and stop sending alerts there? The webhook remains in Discord.`;
  show(`<form data-form="${testing?'test-hook':'remove-hook'}" data-id="${id}" data-hook-name="${label}">
    ${dialogHead(title,desc)}${inlineError}
    <div class="actions end"><button type="button" class="secondary" data-act="close">Cancel</button>
    <button type="submit" class="primary ${testing?'':'destructive'}">${testing?'Send test message':'Remove webhook'}</button></div>
  </form>`,'button.secondary');
}

function settings() {
  const s=state.settings;
  ui.innerHTML=header('Settings','Manage notifications and app updates on this PC.')+
  `<div class="settings">
    ${notificationSettings()}
    <section class="panel webhooks" aria-labelledby="hook-title">
      <div class="hook-heading">
        <h2 id="hook-title">Discord webhooks <span class="pill" id="hook-count"></span></h2>
        ${primary('add-hook','Add webhook')}
      </div>
      <p>Choose which Discord channels receive undercut and price alerts. Anyone in a channel can see the alerts you send there.</p>
      <fieldset id="watch-delivery-mode" aria-describedby="delivery-help">
        <legend>Watchlist delivery</legend>
        <div class="seg">
          <label><input type="radio" name="deliveryMode" value="global"><span>Global</span></label>
          <label><input type="radio" name="deliveryMode" value="per-watch"><span>Set up per watch</span></label>
        </div>
        <p id="delivery-help" class="hint"></p>
        <a id="delivery-watchlist" href="#watchlist" hidden>Open Watchlist ${icon('right')}</a>
      </fieldset>
      <ul id="webhook-list" aria-label="Saved Discord webhooks"></ul>
    </section>
    <div class="stack"><section class="panel"><h2>App updates</h2>
      <p>Installed version · ${esc(state.version)}</p>
      ${checkbox('autoCheck','Check automatically on startup',s.autoCheck)}
      <p class="hint">Checks GitHub for new releases and announcements. You choose when to install.</p>
      <div id="update-status"></div>
    </section>
    <section class="panel"><h2>Background monitoring</h2>
      <p>Closing this tab keeps the app running. Stop it to end market checks and webhook delivery.</p>
      <button class="secondary danger" data-act="quit">${icon('power')}Stop app</button>
    </section></div>
  </div>`;
  deliveryMode();
  webhookList();
  statusSettings();
}
function statusSettings() {
  const slot=$('#update-status');
  if(!slot) return;
  const n=state.news;
  const html=`<p class="hint">${n.checked?'Last checked '+esc(stamp(n.checked)):'No checks yet'}</p>
  ${n.error?`<p class="error">${esc(n.error)}</p>`:''}<div class="actions">${checkButton()}
  ${n.latest&&trustedLink(n.url)?outbound(n.url,'Get '+n.latest):''}</div>`;
  if (slot.dataset.fetch!==html) {slot.innerHTML=html;slot.dataset.fetch=html;}
  $('#notification-error').textContent=state.notificationError||'';
  $('#notification-error').hidden=!state.notificationError;
}
function targetControls(s) {
  const scope=s.scope||'world';
  const choices=Object.keys(scopes).map(key=>{
    const choices=new Map();
    for(const w of state.worlds) {
      const value=scopeName(w,key);
      const entry=choices.get(value)||{size:0,example:w};
      entry.size++;
      choices.set(value,entry);
    }
    const options=Array.from(choices).sort(([a],[b])=>a.localeCompare(b)).map(([name,{example:w,size}])=>{
      const hint=key==='world'?w.dc+' · '+w.region:(key==='dc'?w.region+' · ':'')+noun(size,'world');
      return `<label class="choice"><input type="checkbox" name="targets" value="${esc(name)}" data-size="${size}" ${tick(scope===key&&s.targets?.includes(name))}>
        <span>${esc(name)}<small>${esc(hint)}</small></span></label>`;
    }).join('');
    return `<fieldset data-scope="${key}" ${key===scope?'':'hidden disabled'} aria-label="${scopes[key]} choices">${options}</fieldset>`;
  }).join('');
  return `<fieldset id="snipe-scope">
    <legend>Markets to check</legend>
    <div class="seg">${Object.entries(scopes).map(([k,v])=>`<label><input name="scope" type="radio" value="${k}" ${tick(k===scope)}><span>${v}</span></label>`).join('')}</div>
    <div class="target-tools">
      <div class="field">${icon('search')}<input type="search" id="target-query" aria-label="Filter markets" placeholder="Filter markets" autocomplete="off"></div>
      <button type="button" class="link" data-act="select-targets">Select all</button>
      <button type="button" class="link" data-act="clear-targets">Clear</button>
    </div>
    <div id="target-list">${choices}<p class="hint" id="no-targets" hidden>No matching markets.</p></div>
    <p class="hint" role="status" id="target-total"></p>
  </fieldset>`;
}
function filterTargets() {
  const scope=$('#snipe-scope input[name=scope]:checked').value;
  const q=$('#target-query').value.trim().toLowerCase();
  const all=$('[data-act="select-targets"]');
  all.textContent=q?'Select shown':'Select all';
  for (const group of $$('#target-list fieldset')) {
    group.disabled=group.hidden=group.dataset.scope!==scope;
    if (group.hidden) continue;
    let shown=0, selected=0, worlds=0;
    for(const row of $$('label',group)) {
      row.hidden=!row.textContent.toLowerCase().includes(q);
      if (!row.hidden) shown++;
      const box=$('input',row);
      if(box.checked) {selected++;worlds+=Number(box.dataset.size);}
    }
    all.disabled=!shown;
    $('#no-targets').hidden=!!shown;
    const amount=scope==='world'?noun(worlds,'world')+' selected':
      noun(selected,scopes[scope].toLowerCase())+' selected · '+noun(worlds,'world');
    $('#target-total').textContent=amount+' · Quantities are counted per world.';
  }
}
function ruleChoice(name, text, checked, help) {
  return `<div class="rule-choice">
    ${checkbox(name,text,checked)}
    <button type="button" class="rule-info" aria-label="Help for ${esc(text)}" aria-expanded="false" aria-describedby="tip-${name}" aria-controls="tip-${name}">${icon('info')}</button>
    <div role="tooltip" class="rule-tip" id="tip-${name}" hidden>${help}</div>
  </div>`;
}

// Keep the help button outside the label so it never changes the rule.
function closeRuleTip() {
  const button=$('.rule-info[aria-expanded="true"]',modal);
  if (!button) return false;
  button.setAttribute('aria-expanded','false');
  button.nextElementSibling.hidden=true;
  delete button.dataset.pinned;
  return true;
}
function bindRuleTips() {
  for (const button of $$('.rule-info',modal)) {
    const tip=button.nextElementSibling;
    const open=()=>{
      if (!tip.hidden) return;
      closeRuleTip();
      button.setAttribute('aria-expanded','true');
      tip.hidden=false;
      const row=button.parentElement.getBoundingClientRect(), bounds=modal.getBoundingClientRect();
      const above=row.top-bounds.top, below=bounds.bottom-row.bottom;
      tip.classList.toggle('below',above<tip.offsetHeight+6 && below>above);
    };
    button.addEventListener('pointerenter',e=>{if(e.pointerType==='mouse') open();});
    button.addEventListener('focus',()=>{if(button.matches(':focus-visible')) open();});
    button.addEventListener('click',()=>{
      if(button.dataset.pinned) return closeRuleTip();
      open();
      button.dataset.pinned='true';
    });
    button.addEventListener('blur',()=>{if(!tip.hidden) closeRuleTip();});
    button.parentElement.addEventListener('pointerleave',()=>{
      if(!tip.hidden && !button.dataset.pinned && !button.matches(':focus-visible')) closeRuleTip();
    });
  }
}
modal.addEventListener('keydown',e=>{
  if(e.key==='Escape' && closeRuleTip()) e.preventDefault();
});
modal.addEventListener('pointerdown',e=>{
  if(!e.target.closest('.rule-info,.rule-tip')) closeRuleTip();
});
function alertMode(sniping,editing) {
  closeRuleTip();
  const form=$('form',modal);
  form.dataset.form=sniping?'snipe':'watch';
  const heading=$('#dialog-title');
  heading.textContent=editing?(sniping?'Edit price snipe':'Edit watch'):'Add an item';
  $('.dialog-head + p',form).textContent=sniping?'Find listings at or below your price on the markets you choose. No retainer required.':'These rules apply to every world on your retainer list.';
  for(const tab of $$('[data-act="alert-mode"]',form)) {
    const current=tab.dataset.mode===form.dataset.form;
    tab.setAttribute('aria-selected',String(current));
    tab.tabIndex=current?0:-1;
  }
  $('#watch-options').hidden=$('#watch-options').disabled=sniping;
  watchWebhook();
  $('#snipe-scope').hidden=$('#snipe-scope').disabled=!sniping;
  $('#price-fields').hidden=$('#price-fields').disabled=!sniping&&!form.elements.price.checked;
  $('button[type=submit]',form).textContent=editing?'Save changes':sniping?'Add snipe':'Add to watchlist';
  clearError(form);
  hideMatches();
  if (!editing) {
    renderMatches();
    if(selected) $('#search-status').textContent=alreadyWatching(selected.id)?'Already on your watchlist. Switch to price snipe alerts to set a separate rule.':'Selected · Item '+selected.id;
  }
  if(sniping) filterTargets();
}
function editWatch(id, sniping=false) {
  const w=(sniping?snipe(id):watch(id)) || {quality:'any',target:0,minimum:1,combined:false,undercut:true};
  selected=id?{id:w.item,name:w.name}:null;
  results=[];active=-1;
  show(`<form data-form="${sniping?'snipe':'watch'}" data-id="${id}" class="item-editor">
    ${dialogHead('Add an item','')}
    ${id?'':`<div class="alert-tabs" role="tablist" aria-label="Alert type">
      <button type="button" role="tab" data-act="alert-mode" data-mode="watch">${icon('drop')}Undercut alerts</button>
      <button type="button" role="tab" data-act="alert-mode" data-mode="snipe">${icon('ticket')}Price snipe alerts</button>
    </div>`}
    <div class="editor-fields"><div class="item-criteria">
    ${id?`<div class="item-head">${esc(w.name)}</div>`:
    `<label for="search">Marketable item</label>
      <div class="search-box"><div class="field">${icon('search')}<input role="combobox" id="search" type="text" required
       aria-expanded="false" aria-controls="matches" aria-autocomplete="list" placeholder="Search by item name or ID" maxlength="100" autocomplete="off"></div>
       <div class="results" id="matches" role="listbox" aria-label="Item results" hidden></div></div>
      <div id="search-status" class="hint" role="status"></div>`}
    <fieldset><legend>Quality</legend><div class="seg">
    ${[['any','Any quality'],['hq','HQ only'],['nq','NQ only']].map(([k,v])=>`<label><input type="radio" name="quality" value="${k}" ${tick(w.quality===k)}><span>${v}</span></label>`).join('')}</div></fieldset>
    <fieldset id="watch-options">
      ${ruleChoice('undercut','Alert me when a retainer is undercut',w.undercut,
        '<strong>When do I get an alert?</strong>If you list at 75 gil and another seller on that world lists at 74 gil, you’ll get an alert. Ties and your own retainers don’t count.')}
      <div class="rule">${ruleChoice('price','Set a price target on my retainer worlds',!!w.target,
        '<strong>Which worlds are checked?</strong>Each world where you added a retainer. You’ll get an alert when enough units are available at or below your maximum price on one world. For other worlds, use Price snipe alerts.')}</div>
    </fieldset>
      <fieldset id="price-fields" ${w.target?'':'disabled hidden'}>
        <div class="pair">
          <div><label for="target">Max gil per unit</label><input type="number" name="target" id="target" min="1" max="999999999" required value="${w.target||''}"></div>
          <div><label for="minimum">Minimum units</label><input type="number" name="minimum" id="minimum" min="1" max="999999999" required value="${w.minimum}"></div>
        </div>
        ${ruleChoice('combined','Combine quantities across matching stacks',w.combined,
          '<strong>Example with a 1,500-unit minimum</strong><span><b>On</b> Stacks of 600 and 1,000 on the same world add up to 1,600 and qualify.</span><span><b>Off</b> One stack must have at least 1,500 units.</span>Only stacks that meet your price and quality rules count.')}
      </fieldset>
      <fieldset id="watch-delivery" hidden disabled></fieldset>
    </div>
    ${targetControls(w)}
    </div>
    ${inlineError}
    <div class="actions end">${id?`<button type="button" data-act="${sniping?'remove-snipe':'remove-watch'}" data-id="${id}" class="link danger">${icon('trash')}Remove</button>`:''}
    <button type="submit" class="primary">${id?'Save changes':'Add to watchlist'}</button></div>
    </form>`,id?'input:checked':'#search');
  alertMode(sniping,!!id);
  bindRuleTips();
}
function hideMatches() {
  if (!$('#search')) return;
  $('#matches').hidden=true;
  $('#search').setAttribute('aria-expanded','false');
  $('#search').removeAttribute('aria-activedescendant');
  active=-1;
}
function alreadyWatching(id) {
  return !!(modal.querySelector('form[data-form="watch"]') && watch(id));
}
function renderMatches() {
  $('#matches').innerHTML=results.map((item,i)=>`<div role="option" aria-disabled="${alreadyWatching(item.id)}" aria-selected="false" data-act="choose" data-id="${i}" id="match-${i}">${esc(item.name)}<small>${alreadyWatching(item.id)?'Watching':'#'+item.id}</small></div>`).join('');
}
function choose(i) {
  if (!results[i]||alreadyWatching(results[i].id)) return;
  selected=results[i];lookup++;
  $('#search').value=selected.name;
  hideMatches();
  $('#search-status').textContent='Selected · Item '+selected.id;
}
function findItems() {
  const search=$('#search'), q=search.value.trim(), status=$('#search-status');
  clearTimeout(searchTimer);
  const token=++lookup;
  selected=null;results=[];
  hideMatches();
  clearError(search.form);
  if (q.length<2 && !/^\d+$/.test(q)) {
    status.textContent=q?'Enter at least two letters.':'';
    return;
  }
  status.textContent='Looking up items…';
  searchTimer=setTimeout(async()=>{
    try {
      const found=await readJSON('search?q='+encodeURIComponent(q));
      if(token!==lookup||!search.isConnected) return;
      results=found||[];
      status.textContent=results.length?(results.length===1?'1 match':results.length+' matches')+' found. Choose an item.':'No matching items. Try another name or item ID.';
      if (!results.length) return;
      renderMatches();
      if (document.activeElement===search) openMatches();
    } catch(e) { if(token===lookup) status.textContent=e.message; }
  },380);
}
function openMatches() {
  if (!results.length || selected) return;
  $('#matches').hidden=false;
  $('#search').setAttribute('aria-expanded','true');
}
function searchKeys(e) {
  if (e.target.dataset.act==='alert-mode' && ['ArrowLeft','ArrowRight','Home','End'].includes(e.key)) {
    e.preventDefault();
    const mode=e.key==='Home'?'watch':e.key==='End'?'snipe':e.target.dataset.mode==='watch'?'snipe':'watch';
    const button=$(`[data-mode="${mode}"]`);
    button.focus();button.click();return;
  }
  if(e.target.id==='target-query' && e.key==='Enter') {e.preventDefault();return;}
  if(e.target.id!=='search') return;
  if (e.key==='Escape'&&!$('#matches').hidden) {e.preventDefault();hideMatches();return;}
  if (e.key==='Enter'&&!selected) {
    e.preventDefault();
    if (active>=0) choose(active);
    else if(results.length===1) choose(0);
    else openMatches();
    return;
  }
  if (!['ArrowUp','ArrowDown'].includes(e.key)||selected||!results.length) return;
  e.preventDefault();
  openMatches();
  for(let i=0;i<results.length;i++) {
    active=active===-1?(e.key==='ArrowDown'?0:results.length-1):(active+(e.key==='ArrowDown'?1:-1)+results.length)%results.length;
    if (!alreadyWatching(results[active].id)) break;
  }
  $$('[role=option]').forEach((el,i)=>el.setAttribute('aria-selected',String(i===active)));
  $('#search').setAttribute('aria-activedescendant','match-'+active);
  $('#match-'+active).scrollIntoView({block:'nearest'});
}
function confirmPanel(action,id,title,desc,verb) {
  show(`<form data-form="${action}" data-id="${id}">${dialogHead(title,desc)}${inlineError}
  <div class="actions end"><button type="button" class="secondary" data-act="close">Cancel</button><button type="submit" class="primary destructive">${verb}</button></div></form>`,'button.secondary');
}
function resetFilters() {
  query='';filter='all';worldFilter=0;
}
document.addEventListener('submit',async e=>{
  e.preventDefault();
  const form=e.target;
  const data=new FormData(form);
  const id=Number(form.dataset.id);
  switch(form.dataset.form) {
    case 'notifications':
      return save('notifications',notificationValues(form),'Notifications saved',form,{keep:true});
    case 'retainers': {
      const world=id||Number(data.get('world'));
      const names=String(data.get('names')).split(/[,\n]/).map(n=>n.trim()).filter(Boolean);
      if (!names.length) return fail('Enter at least one retainer name.',form);
      const retainers=state.retainers.filter(r=>r.world!==id).concat(names.map(name=>({world,name})));
      resetFilters();
      return save('retainers',{retainers},'Retainers saved',form);
    }
    case 'snipe': {
      if (!selected) return fail('Select an item from the search results.',form);
      const targets=data.getAll('targets');
      if (!targets.length) return fail('Choose one or more markets to check.',form);
      if (id && !snipe(id)) return fail('This snipe has already been removed.',form);
      const next={id:id||Date.now(),name:selected.name,item:selected.id,quality:data.get('quality'),
        target:Number(data.get('target')),minimum:Number(data.get('minimum')),combined:data.has('combined'),
        scope:data.get('scope'),targets,paused:snipe(id)?.paused||false};
      const snipes=id?state.snipes.map(s=>s.id===id?next:s):[next,...state.snipes];
      snipeQuery='';
      if (await save('snipes',{snipes},id?'Snipe saved':'Price snipe added',form)) location.hash='snipes';
      return;
    }
    case 'remove-snipe':
      openSnipes.delete(id);
      return save('snipes',{snipes:state.snipes.filter(s=>s.id!==id)},'Price snipe removed',form);
    case 'watch': {
      if (!selected) return fail('Select an item from the search results.',form);
      if (!id && watch(selected.id)) return fail('This item is already on your watchlist. Choose another item or set a price snipe.',form);
      if (!state.retainers.length) return fail('Add a retainer first, or switch to price snipe alerts.',form);
      if (!data.has('undercut')&&!data.has('price')) return fail('Choose at least one alert.',form);
      const next={name:selected.name,item:selected.id,quality:data.get('quality'),undercut:data.has('undercut'),
        target:Number(data.get('target')),minimum:Number(data.get('minimum')||1),combined:data.has('combined'),paused:watch(id)?.paused||false};
      const channel=state.settings.perWatch?Number(data.get('webhookId')):watch(id)?.webhookId;
      if(channel) next.webhookId=channel;
      const watches=id?state.watches.map(w=>w.item===id?next:w):[next,...state.watches];
      resetFilters();
      if(await save('watches',{watches},id?'Watch saved':'Item added',form)) location.hash='watchlist';
      return;
    }
    case 'webhook': {
      const name=data.get('name').trim();
      const webhookURL=data.get('hook').trim();
      if(!name) return fail('Give this webhook a name.',form);
      if(id && !state.webhooks.some(h=>h.id===id)) return fail('This webhook was removed. Add it again to save a new destination.',form);
      const normalize=value=>value.trim().toLowerCase().replace(/\s+/g,' ');
      if(state.webhooks.some(h=>h.id!==id && normalize(h.name)===normalize(name))) return fail('That name is in use. Choose a unique webhook name.',form);
      if(!id && !webhookURL) return fail('Enter a Discord webhook URL.',form);
      const hook={id,name,sendPrice:data.has('sendPrice'),sendUndercut:data.has('sendUndercut')};
      if(webhookURL) hook.webhookURL=webhookURL;
      const test=e.submitter?.value==='test';
      const saved=await save('webhooks',hook,test?'':id?'Webhook updated':'Webhook added',form,{keep:true,keepDialog:test});
      if(!saved || !test || !modal.open || !modal.contains(form)) return;
      const destination=state.webhooks.find(h=>h.name===name && (!id || h.id===id));
      if(!destination || !$('#offline').hidden) {
        modal.close();
        return notice('Webhook saved. Check the saved destination before sending a test.');
      }
      return confirmWebhook(destination.id,true,true);
    }
    case 'remove-world':
      resetFilters();
      return save('retainers',{retainers:state.retainers.filter(r=>r.world!==id)},'World removed',form);
    case 'remove-watch':
      resetFilters();
      return save('watches',{watches:state.watches.filter(w=>w.item!==id)},'Watch removed',form);
    case 'remove-hook':
    case 'test-hook': {
      const current=state.webhooks.find(h=>h.id===id);
      if(!current || current.name!==form.dataset.hookName) return fail('The destination changed. Close this dialog and check the saved webhooks.',form);
      const test=form.dataset.form==='test-hook';
      return save(test?'test-webhook':'remove-webhook',{id},test?'Test notification sent to '+current.name:'Webhook removed',form,{keep:true});
    }
    case 'quit':return save('quit',{},'',form);
  }
});
document.addEventListener('click', async e=>{
  const el=e.target.closest('[data-act]');
  if(el?.dataset.act==='dismiss-popup' || el?.dataset.act==='show-alerts') return dismissPopup();
  if (!el || !state || locked) return;
  const id=Number(el.dataset.id||0);
  switch(el.dataset.act) {
    case 'pause-logs':return pauseLogs(!pausedLogs);
    case 'reset-logs':
      for(const el of $$('#log-filters select,#logs-search')) el.value='';
      populateLogFilters();logPage=1;return renderLogs();
    case 'logs-prev':
    case 'logs-next':
      logPage+=el.dataset.act==='logs-next'?1:-1;
      return pauseLogs(true);
    case 'export-logs':return exportLogs();
    case 'test-alert':
    case 'preview':return testNotification(el);
    case 'close':return modal.close();
    case 'add-world':
    case 'edit-world':return show(dialogHead(id?'Edit retainers':'Add retainers',id?'Keep one name per line. Delete any names you no longer want to watch.':'Enter the names exactly as they appear in game.')+retainerForm(id),id?'#names':'#world');
    case 'remove-world':return confirmPanel('remove-world',id,'Remove this world?','This removes all retainers on this world. Your watchlist will be kept.','Remove world');
    case 'add-watch':case 'edit-watch':return editWatch(id);
    case 'add-snipe':case 'edit-snipe':return editWatch(id,true);
    case 'alert-mode':
      alertMode(el.dataset.mode==='snipe',false);
      if (!selected && results.length) $('#search').focus();
      return;
    case 'select-targets':
    case 'clear-targets': {
      const select=el.dataset.act==='select-targets';
      const rows=$$('#target-list fieldset:not([hidden]) label');
      for(const row of rows) if(!select || !row.hidden) $('input',row).checked=select;
      clearError(el.form);
      return filterTargets();
    }
    case 'expand-snipe':
      if(openSnipes.has(id)) openSnipes.delete(id); else openSnipes.add(id);
      return renderSnipes();
    case 'reset-snipes':snipeQuery='';return snipes();
    case 'pause-snipe':
      return save('snipes',{snipes:state.snipes.map(s=>s.id===id?{...s,paused:!s.paused}:s)},snipe(id).paused?'Snipe resumed':'Snipe paused');
    case 'remove-snipe':return confirmPanel('remove-snipe',id,'Remove this price snipe?',`Remove the price rule for ${esc(snipe(id)?.name)}? This only affects this snipe.`,'Remove snipe');
    case 'remove-watch':return confirmPanel('remove-watch',id,'Remove this watch?',`Stop watching ${esc(watch(id)?.name)} on every world?`,'Remove item');
    case 'choose':return choose(id);
    case 'pause':return save('watches',{watches:state.watches.map(w=>w.item===id?{...w,paused:!w.paused}:w)},watch(id).paused?'Watch resumed':'Watch paused');
    case 'refresh':return save('refresh',{},'Market refresh requested');
    case 'filter':
      filter=el.dataset.id;
      $$('.tabs button').forEach(b=>b.setAttribute('aria-pressed',String(b===el)));
      return renderRows();
    case 'reset-filter':resetFilters();return dashboard();
    case 'expand': {
      const key=el.dataset.id;
      if(expanded.has(key)) expanded.delete(key); else expanded.add(key);
      return renderRows();
    }
    case 'pick-listing': {
      const [item,world,index]=el.dataset.id.split('-').map(Number);
      const o=state.markets.find(m=>m.item===item && m.world===world)?.own[index];
      if(!o) return;
      const key=item+'-'+world;
      chosenListings.set(key,{index,id:stackID(o)});
      return renderRows(key);
    }
    case 'updates':
      el.disabled=true;
      await save('check-updates',{},'',null,{keep:true});
      if(el.isConnected) el.disabled=!!state.checking;
      return;
    case 'read':return save('read',{},'All alerts marked as read');
    case 'add-hook':
    case 'edit-hook':return editWebhook(id);
    case 'test-hook':
    case 'remove-hook':return confirmWebhook(id,el.dataset.act==='test-hook');
    case 'quit':return confirmPanel('quit',0,'Stop UwU Alerts?','All monitoring stops until you reopen the app. Your settings and alerts stay on this PC.','Stop app');
    case 'feedback':return show(dialogHead('Send feedback','Share an idea in Discord or report a bug on GitHub. Keep webhook URLs and personal details out of your posts.')+
    `<div class="feedback-links">
      <a class="primary" href="https://discord.gg/BzmrUs8ahk" rel="noopener noreferrer" target="_blank">Join UwU Alerts Discord ${icon('external')}</a>
      ${outbound(repo+'/issues/new','Open GitHub Issues')}
    </div>`,'a');
  }
});
document.addEventListener('change',async e=>{
  const el=e.target;
  if(el.name==='deliveryMode') {
    const perWatch=el.value==='per-watch';
    const group=$('#watch-delivery-mode');
    group.disabled=true;
    await save('settings',{perWatch},perWatch?'Per-watch delivery enabled':'Global delivery enabled',null,{keep:true});
    group.disabled=false;
    deliveryMode();
    return;
  }
  if(['webhookId','undercut','price'].includes(el.name)) watchWebhookHint();
  if(el.matches('#log-filters select')) {
    if(el.name==='region'||el.name==='dc') populateLogFilters();
    logPage=1;
    return renderLogs();
  }
  if(el.name==='scope'||el.name==='targets') {
    if(el.name==='scope') {
      $('#target-query').value='';
      $('#target-list').scrollTop=0;
    }
    clearError(el.form);
    return filterTargets();
  }
  if (el.name==='price') {
    const box=$('#price-fields');
    box.hidden=box.disabled=!el.checked;
    if(el.checked) $('#target').focus();
  } else if(el.id==='world-filter') {
    worldFilter=Number(el.value);renderRows();
  } else if(el.name==='autoCheck') {
    el.disabled=true;
    await save('settings',{autoCheck:el.checked},'Update preference saved',null,{keep:true});
    el.checked=state.settings.autoCheck;
    el.disabled=false;
  }
});
document.addEventListener('input',e=>{
  if(e.target.id==='logs-search') {logPage=1;renderLogs();}
  if(e.target.id==='snipe-filter') {snipeQuery=e.target.value;renderSnipes();}
  if(e.target.id==='target-query') {$('#target-list').scrollTop=0;filterTargets();}
  if (e.target.form?.dataset.form==='notifications') {
    const form=e.target.form;
    clearError(form);
    const draft=notificationValues(form);
    notificationDraft=JSON.stringify(draft)===JSON.stringify(state.notifications)?null:draft;
    $('#save-status').textContent=notificationDraft?'Unsaved changes':'';
    $('#volume-value').textContent=draft.volume+'%';
    $('#volume').setAttribute('aria-valuetext',draft.volume+' percent');
  }
  if(e.target.id==='filter') {query=e.target.value;renderRows();}
  if(e.target.id==='search') findItems();
});
document.addEventListener('keydown',searchKeys);
document.addEventListener('focusin',e=>{ if(e.target.id==='search') openMatches(); });
document.addEventListener('pointerdown',e=>{
  if(e.target.closest('[role=option]')) { if(e.pointerType==='mouse') e.preventDefault(); }
  else if(!e.target.closest('.search-box')) hideMatches();
});
document.addEventListener('focusout',e=>{
  if(e.target.id==='search'&&e.relatedTarget) hideMatches();
});
window.addEventListener('hashchange',()=>{
  if(modal.open) modal.close();
  page=pageName();
  resetFilters();
  if(state&&!quit) {render();ui.focus({preventScroll:true});window.scrollTo(0,0);}
});
// The local service owns the feed connection. A browser's EventSource
// only signals that a snapshot changed and cannot establish feed health.
const modeNames={idle:'Scanner idle',connecting:'Connecting to feed',live:'Live feed connected',
  polling:'Scheduled checks',reconnecting:'Reconnecting to feed'};
const logKinds={undercut:'Undercut',price:'Price alert',snipe:'Price snipe',feed:'Live feed',scanner:'Scanner'};
const logOutcomes={ok:'OK',error:'Failed',retry:'Retry',info:'Info'};
const logSize=40;
let logSnapshot=null, logPage=1, pausedLogs=false, logLoading=false, logTimer, logAfter=0;
function scannerStatus(verifying=false) {
  const r=verifying?null:state?.runner;
  const offline=!$('#offline').hidden;
  const backoff=r?.backoffUntil>seconds();
  const warning=!!(r?.recentErrors || r?.error || backoff);
  const mode=offline?'offline':r?.mode;
  const title=offline?'Dashboard disconnected':modeNames[mode]||'Waiting for status';
  const indicator=$('#scanner-mode');
  indicator.dataset.status=offline?'offline':warning?'warning':mode||'unknown';
  indicator.textContent=title;
  const metrics=$('#scanner-metrics');
  const more=$('#runner-detail');
  if(!r || offline) {
    metrics.textContent='';
    if(more) more.textContent='Scanner status unavailable. Showing the last loaded records.';
    return;
  }
  const delayed=backoff?`<span class="warn">Retry after ${esc(new Date(r.backoffUntil*1000).toLocaleTimeString())}</span>`:'';
  metrics.innerHTML=`<span>${noun(r.markets||0,'market')}</span>
    <span>${count(r.pending||0)} due</span>
    <span>${noun(r.requests||0,'request')}</span>
    <span class="${r.failures?'warn':''}">${count(r.failures||0)} failed</span>
    ${r.recentErrors?`<span class="bad">${noun(r.recentErrors,'market')} with errors</span>`:''}
    ${r.error?'<span class="bad">Log storage issue</span>':''}
    ${delayed || (r.lastCheck?`<span>Checked ${age(r.lastCheck)}</span>`:'')}`;
  if (!more) return;
  more.innerHTML=`<dl>${[['Last check',r.lastCheck],['Last successful check',r.lastSuccess],['Watched market update',r.lastEvent],['Socket heartbeat',r.lastHeartbeat]]
    .map(([key,t])=>`<div><dt>${key}</dt><dd>${t?`${esc(new Date(t*1000).toLocaleTimeString())} <span>· ${age(t)}</span>`:'—'}</dd></div>`).join('')}</dl>
    ${r.error?`<p class="error">${esc(r.error)}</p>`:''}`;
}
function logFilter(name,label,all,options={}) {
  return `<div><label for="logs-${name}">${label}</label><div class="field">
    <select id="logs-${name}" name="${name}"><option value="">${all}</option>
    ${Object.entries(options).map(([k,v])=>`<option value="${esc(k)}">${esc(v)}</option>`).join('')}</select>${icon('down')}</div></div>`;
}
function runnerPage() {
  pausedLogs=false;
  logPage=1;
  ui.innerHTML=header('Runner logs','Request counts cover this session. Times use your local time zone.',
    `<button type="button" class="secondary" data-act="pause-logs" aria-pressed="false">${icon('pause')}Pause view</button>
    <button type="button" class="primary" data-act="export-logs" disabled>Export JSON</button>`)+
    `<section id="runner-detail" aria-label="Latest scanner activity"></section>
    <section class="panel runner-panel" aria-label="Activity history">
      <div id="log-filters">
        <div><label for="logs-search">Item</label><div class="field">${icon('search')}<input id="logs-search" type="search" autocomplete="off" placeholder="Name or ID"></div></div>
        ${logFilter('kind','Activity','All activity',logKinds)}
        ${logFilter('outcome','Outcome','All outcomes',{problems:'Failures and retries',...logOutcomes})}
        ${logFilter('region','Region','All regions')}
        ${logFilter('dc','Data center','All data centers')}
        ${logFilter('world','World','All worlds')}
        <button type="button" class="link" data-act="reset-logs">Reset</button>
      </div>
      <div id="log-error" role="status" class="error" hidden></div>
      <div class="logs-meta">
        <span id="logs-count" role="status"></span>
        <div class="logs-pages" hidden>
          ${tool('logs-prev','Previous page','right')}<span id="logs-page"></span>${tool('logs-next','Next page','right')}
        </div>
      </div>
      <div id="log-results"></div>
    </section>`;
  scannerStatus();
  populateLogFilters();
  renderLogs();
  requestLogs(true);
}
function populateLogFilters() {
  // Keep more specific selections when the parent scope still contains them.
  let worlds=state.worlds;
  for(const field of ['region','dc','world']) {
    const select=$('#logs-'+field), previous=select.value;
    const map=new Map(worlds.map(w=>field==='world'?[String(w.id),w.name]:[w[field],w[field]]));
    select.length=1;
    for (const [value,label] of [...map].sort((a,b)=>a[1].localeCompare(b[1]))) select.add(new Option(label,value));
    if(map.has(previous)) select.value=previous;
    if(select.value) worlds=worlds.filter(w=>field==='world'?String(w.id)===select.value:w[field]===select.value);
  }
}
function logFilters() {
  return Object.fromEntries($$('#log-filters select,#logs-search').map(el=>[el.id.slice(5),el.value.trim()]));
}
function filteredLogs() {
  const f=logFilters(), query=f.search.toLowerCase();
  return (logSnapshot?.entries||[]).filter(row=>{
    if(f.kind && row.kind!==f.kind) return false;
    if(f.outcome==='problems'?!['error','retry'].includes(row.status):f.outcome && row.status!==f.outcome) return false;
    if(f.region && f.region!==row.region || f.dc && f.dc!==row.dc || f.world && Number(f.world)!==row.world) return false;
    return !query || (row.name+' '+(row.item||'')).toLowerCase().includes(query);
  });
}
// The export and the view share this explicit field list. Never include
// arbitrary API data, dashboard settings or Discord configuration.
function runnerEntry(entry,byID) {
  const row={};
  for(const key of ['id','at','world','item','durationMs','httpStatus','uploadMs','retryMs','listings','batch']) {
    if(Number.isFinite(entry[key])) row[key]=entry[key];
  }
  for(const key of ['kind','status','name','message','source']) {
    row[key]=String(entry[key]||'').replace(/https?:\/\/\S+/gi,'[link omitted]');
  }
  const location=byID.get(row.world);
  if(location) Object.assign(row,{worldName:location.name,region:location.region,dc:location.dc});
  return row;
}
function requestLogs(force=false) {
  if(quit || document.hidden || page!=='logs'|| pausedLogs || logLoading || !$('#offline').hidden) return;
  if(!force && logSnapshot && logSnapshot.revision===state.runner?.revision && $('#log-error').hidden) return;
  if(logTimer) return;
  logTimer=setTimeout(loadLogs,force?0:Math.max(0,logAfter-Date.now()));
}
async function loadLogs() {
  logTimer=null;
  if(quit || document.hidden || page!=='logs' || pausedLogs || !$('#offline').hidden) return;
  logLoading=true;
  try {
    const payload=await readJSON('runner');
    if(quit || page!=='logs' || pausedLogs) return;
    const byID=new Map(state.worlds.map(w=>[w.id,w]));
    const limit=Math.min(500,Math.max(1,payload.limit||500));
    logSnapshot={limit,revision:payload.revision,entries:(payload.entries||[]).slice(0,limit).map(e=>runnerEntry(e,byID))};
    $('#log-error').hidden=true;
    renderLogs();
  } catch {
    if(quit || page!=='logs') return;
    const msg=$('#log-error');
    msg.hidden=false;
    msg.textContent=logSnapshot?'Logs could not refresh. Showing the last loaded records.':'Could not load the runner logs. Retrying shortly.';
  } finally {
    logLoading=false;
    logAfter=Date.now()+650;
    if(logSnapshot && state.runner?.revision>logSnapshot.revision && $('#log-error')?.hidden) requestLogs();
  }
}
function logDuration(ms) {
  if(ms<1000) return count(Math.round(ms))+' ms';
  if(ms<60000) return count(Math.round(ms/100)/10)+' s';
  if(ms<3600000) return count(Math.floor(ms/60000))+' min';
  if(ms<86400000) return count(Math.floor(ms/3600000))+' h';
  return count(Math.floor(ms/86400000))+' d';
}
function renderLogEntry(row) {
  const at=new Date(row.at);
  const details=[];
  if(row.httpStatus) details.push('HTTP '+row.httpStatus);
  if(row.retryMs) details.push('Retry in '+logDuration(row.retryMs));
  if(row.uploadMs) details.push('Upload age '+logDuration(Math.max(0,row.at-row.uploadMs)));
  if(row.listings>0) details.push(noun(row.listings,'listing'));
  if(row.batch>1) details.push(noun(row.batch,'item')+' in batch');
  const outcome={ok:'good',error:'bad',retry:'warn'}[row.status]||'';
  return `<tr>
    <td class="log-at"><time datetime="${at.toISOString()}">${esc(at.toLocaleTimeString())}<small>${esc(at.toLocaleDateString())}</small></time></td>
    <td class="log-activity">${esc(logKinds[row.kind]||row.kind)}<small>${esc(row.source)}</small></td>
    <td class="log-status"><span class="pill ${outcome}">${esc(logOutcomes[row.status]||row.status)}</span></td>
    <td class="log-place"><strong>${esc(row.name|| (row.item?'Item '+row.item:'—'))}</strong>${row.item&&row.name?` <span>#${row.item}</span>`:''}
      ${row.worldName?`<small>${esc([row.worldName,row.dc,row.region].join(' · '))}</small>`:''}</td>
    <td class="log-notes">${esc(row.message)}${details.length?`<small>${details.join(' · ')}</small>`:''}</td>
    <td class="log-duration">${row.durationMs>0?logDuration(row.durationMs):'—'}</td>
  </tr>`;
}
function renderLogs() {
  const box=$('#log-results');
  if(!box) return;
  const all=filteredLogs(), total=all.length;
  const pages=Math.max(1,Math.ceil(total/logSize));
  logPage=Math.min(pages,Math.max(logPage,1));
  const offset=(logPage-1)*logSize;
  const rows=all.slice(offset,offset+logSize);
  const prefix=pausedLogs?'View paused · ':'';
  const progress=total?`${offset+1}–${offset+rows.length} of ${noun(total,'record')}`:'0 records';
  $('#logs-count').textContent=logSnapshot?prefix+progress+' · Up to '+count(logSnapshot.limit)+' retained':pausedLogs?'View paused':'Loading activity…';
  $('[data-act="export-logs"]').disabled=!total;
  $('.logs-pages').hidden=pages===1;
  $('#logs-page').textContent=logPage+' / '+pages;
  $('[data-act="logs-prev"]').disabled=logPage===1;
  $('[data-act="logs-next"]').disabled=logPage===pages;
  if(!logSnapshot) return;
  box.innerHTML=total?`<table aria-label="Runner activity, newest first">
    <thead><tr><th>When</th><th>Activity</th><th>Outcome</th><th>Item / Location</th><th>Details</th><th>Duration</th></tr></thead>
    <tbody>${rows.map(renderLogEntry).join('')}</tbody>
    </table>`:
    logSnapshot.entries.length?'<div class="blank"><h3>No matching records</h3><button class="link" data-act="reset-logs">Clear filters</button></div>':
      '<div class="blank"><h3>No activity recorded yet</h3><p>Market checks and feed updates will appear here.</p></div>';
}
function pauseLogs(paused) {
  pausedLogs=paused;
  const button=$('[data-act="pause-logs"]');
  button.setAttribute('aria-pressed',String(paused));
  button.innerHTML=paused?icon('play')+'Resume view':icon('pause')+'Pause view';
  if (!paused) {logPage=1;requestLogs(true);}
  renderLogs();
}
function exportLogs() {
  const entries=filteredLogs();
  if(!entries.length) return;
  const exportedAt=new Date().toISOString();
  const payload={exportedAt,entries};
  const blob=new Blob([JSON.stringify(payload,null,2)],{type:'application/json'});
  const link=document.createElement('a');
  link.href=URL.createObjectURL(blob);
  link.download='UwU-Alerts-runner-'+exportedAt.slice(0,19).replaceAll(':','-')+'.json';
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(()=>URL.revokeObjectURL(link.href),10000);
}

function watchEvents() {
  events?.close();
  if (quit || document.hidden || !window.EventSource) return;
  events=new EventSource('/api/events');
  events.onmessage=scheduleSync;
  events.onerror=()=>{
    if (quit || document.hidden) return;
    scannerStatus(true);
    scheduleSync();
  };
}
sync();
watchEvents();
setInterval(()=>{
  if(quit||document.hidden) return;
  $$('time[data-at]').forEach(el=>el.textContent=timeAgo(Number(el.dataset.at)));
  sync();
},4000);
document.addEventListener('visibilitychange',()=>{
  watchEvents();
  if(!quit&&!document.hidden) {scannerStatus(true);sync();deliverPopup();}
});
})();
