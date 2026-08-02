const grid = document.querySelector('#monitorGrid');
const empty = document.querySelector('#emptyState');
const dialog = document.querySelector('#monitorDialog');
const form = document.querySelector('#monitorForm');
let monitors = [];

async function api(path, options = {}) {
  const response = await fetch(path, {headers: {'Content-Type':'application/json'}, ...options});
  if (!response.ok) { const body = await response.json().catch(() => ({})); throw new Error(body.error || `Request failed (${response.status})`); }
  return response.status === 204 ? null : response.json();
}

function latest(m) { return m.history?.at(-1); }
function uptime(m) { if (!m.history?.length) return null; return Math.round(m.history.filter(x => x.online).length / m.history.length * 10000) / 100; }
function escapeHTML(value) { return String(value).replace(/[&<>'"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;',"'":'&#39;','"':'&quot;'}[c])); }

function render() {
  empty.classList.toggle('show', monitors.length === 0);
  grid.innerHTML = monitors.map(m => {
    const last = latest(m); const state = !last ? 'pending' : last.online ? 'up' : 'down';
    const history = (m.history || []).slice(-35);
    const max = Math.max(1, ...history.map(x => x.latencyMs));
    const bars = history.length ? history.map(x => `<i class="bar ${x.online ? '' : 'down'}" style="height:${Math.max(9, x.latencyMs/max*100)}%" title="${x.latencyMs} ms"></i>`).join('') : '<span class="url">Waiting for the first check…</span>';
    return `<article class="monitor-card ${state}"><div class="card-top"><span class="status"><i></i>${state === 'up' ? 'OPERATIONAL' : state === 'down' ? 'OUTAGE' : 'CHECKING'}</span><button class="card-menu" data-delete="${m.id}" title="Delete monitor">×</button></div><h3>${escapeHTML(m.name)}</h3><div class="url">${escapeHTML(m.url)}</div><div class="sparkline">${bars}</div><div class="card-stats"><div><span>RESPONSE</span><strong>${last ? last.latencyMs + ' ms' : '—'}</strong></div><div><span>UPTIME</span><strong>${uptime(m) === null ? '—' : uptime(m) + '%'}</strong></div><div><span>LAST CHECK</span><strong>${last ? timeAgo(last.time) : 'Waiting'}</strong></div></div><div class="card-actions"><button data-check="${m.id}">Check now</button><button data-copy="${escapeHTML(m.url)}">Copy URL</button></div></article>`;
  }).join('');
  const recent = monitors.map(latest).filter(Boolean);
  document.querySelector('#totalCount').textContent = monitors.length;
  document.querySelector('#upCount').textContent = recent.filter(x => x.online).length;
  document.querySelector('#downCount').textContent = recent.filter(x => !x.online).length;
  document.querySelector('#avgLatency').textContent = recent.length ? Math.round(recent.reduce((a,x) => a+x.latencyMs,0)/recent.length) + ' ms' : '—';
}

function timeAgo(date) { const seconds = Math.max(0, Math.floor((Date.now()-new Date(date))/1000)); if (seconds < 5) return 'just now'; if (seconds < 60) return `${seconds}s ago`; if (seconds < 3600) return `${Math.floor(seconds/60)}m ago`; return `${Math.floor(seconds/3600)}h ago`; }
function toast(text) { const el = document.querySelector('#toast'); el.textContent = text; el.classList.add('show'); clearTimeout(window.toastTimer); window.toastTimer=setTimeout(()=>el.classList.remove('show'),1800); }
async function load() { try { monitors = await api('/api/monitors'); render(); } catch (e) { toast(e.message); } }
function openModal() { document.querySelector('#formError').textContent=''; dialog.showModal(); setTimeout(()=>form.elements.name.focus(),50); }
document.querySelector('#openModal').onclick = openModal;
document.querySelector('#emptyAdd').onclick = openModal;
document.querySelector('#closeModal').onclick = () => dialog.close();
form.addEventListener('submit', async e => { e.preventDefault(); const data = Object.fromEntries(new FormData(form)); data.intervalSeconds = Number(data.intervalSeconds); try { await api('/api/monitors',{method:'POST',body:JSON.stringify(data)}); form.reset(); dialog.close(); toast('Monitor added'); await load(); } catch(err) { document.querySelector('#formError').textContent=err.message; } });
grid.addEventListener('click', async e => { const check=e.target.closest('[data-check]'); const remove=e.target.closest('[data-delete]'); const copy=e.target.closest('[data-copy]'); try { if(check){check.disabled=true;check.textContent='Checking…';await api(`/api/monitors/${check.dataset.check}/check`,{method:'POST'});toast('Check complete');await load()} if(remove&&confirm('Delete this monitor and its history?')){await api(`/api/monitors/${remove.dataset.delete}`,{method:'DELETE'});toast('Monitor deleted');await load()} if(copy){await navigator.clipboard.writeText(copy.dataset.copy);toast('URL copied')}} catch(err){toast(err.message)} });
load(); setInterval(load, 15000); setInterval(render, 5000);
