const form = document.querySelector('#node-form');
const message = document.querySelector('#message');
const nodes = document.querySelector('#nodes');
let selectedNode = null;

function showMessage(text, error = false) {
  message.textContent = text;
  message.classList.toggle('error', error);
}

function contextFromForm(extra = {}) {
  const value = (id) => document.querySelector(id).value.trim();
  return {
    node_id: value('#node-id'),
    hostname: value('#hostname'),
    bmc: { ip: value('#bmc-ip'), username: value('#username'), password: document.querySelector('#password').value },
    extra,
  };
}

async function request(path, options = {}) {
  const response = await fetch(path, options);
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(body.detail || `Request failed (${response.status})`);
  return body;
}

function clearPassword() {
  document.querySelector('#password').value = '';
}

async function loadNodes() {
  try {
    const body = await request('/api/v1/nodes');
    renderNodes(body.nodes || []);
  } catch (error) {
    nodes.innerHTML = '<p class="muted">Unable to load profiles.</p>';
    showMessage(error.message, true);
  }
}

function renderNodes(profiles) {
  nodes.replaceChildren();
  if (!profiles.length) {
    const empty = document.createElement('p');
    empty.className = 'muted';
    empty.textContent = 'No profiles collected yet.';
    nodes.append(empty);
    return;
  }
  for (const profile of profiles) {
    const card = document.createElement('article');
    card.className = 'node';
    const title = document.createElement('div');
    title.className = 'section-heading';
    const heading = document.createElement('h3');
    heading.textContent = profile.hostname || profile.node_id;
    const badge = document.createElement('span');
    badge.className = `badge ${profile.health}`;
    badge.textContent = profile.health;
    title.append(heading, badge);
    card.append(title);
    const meta = document.createElement('p');
    meta.className = 'meta';
    meta.textContent = `${profile.bmc_ip} · power ${profile.power_state || 'unknown'} · ${profile.collected_at}`;
    card.append(meta);
    const details = document.createElement('details');
    const summary = document.createElement('summary');
    summary.textContent = 'Sensors and events';
    details.append(summary);
    const content = document.createElement('div');
    const sensorTitle = document.createElement('h4'); sensorTitle.textContent = 'Sensors'; content.append(sensorTitle);
    if (!profile.sensors?.length) content.append(Object.assign(document.createElement('p'), { textContent: 'No sensor data.' }));
    for (const sensor of profile.sensors || []) {
      const row = document.createElement('p'); row.textContent = `${sensor.name}: ${sensor.reading || '—'} ${sensor.unit || ''} (${sensor.status})`; content.append(row);
    }
    const eventTitle = document.createElement('h4'); eventTitle.textContent = 'Events'; content.append(eventTitle);
    if (!profile.events?.length) content.append(Object.assign(document.createElement('p'), { textContent: 'No events.' }));
    for (const event of profile.events || []) {
      const row = document.createElement('p'); row.textContent = `${event.timestamp || ''} ${event.description} (${event.severity})`; content.append(row);
    }
    details.append(content); card.append(details);
    const select = document.createElement('button'); select.type = 'button'; select.textContent = 'Select node';
    select.addEventListener('click', () => {
      selectedNode = profile.node_id;
      document.querySelector('#node-id').value = profile.node_id;
      document.querySelector('#hostname').value = profile.hostname || '';
      document.querySelector('#bmc-ip').value = profile.bmc_ip || '';
      showMessage(`Selected ${profile.node_id}. Enter BMC credentials for the next operation.`);
    });
    card.append(select); nodes.append(card);
  }
}

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  showMessage('Collecting profile…');
  try {
    const profile = await request('/api/v1/nodes/profile', { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(contextFromForm()) });
    showMessage(profile.detail || 'Profile collected');
    await loadNodes();
  } catch (error) { showMessage(error.message, true); }
  finally { clearPassword(); }
});

for (const button of document.querySelectorAll('[data-action]')) {
  button.addEventListener('click', async () => {
    const action = button.dataset.action;
    if ((action === 'power.reboot' || action === 'power.poweroff' || action === 'image.mount' || action === 'boot.pxe_once') && !window.confirm(`Confirm ${action} for ${selectedNode || document.querySelector('#node-id').value || 'this node'}?`)) return;
    let extra = {};
    if (action === 'image.mount') {
      const url = document.querySelector('#image-url').value.trim();
      if (!url) { showMessage('Enter a remote image URL first.', true); return; }
      extra.url = url;
    }
    showMessage(`Running ${action}…`);
    try {
      const body = await request(`/actions/${action}`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(contextFromForm(extra)) });
      showMessage(body.detail || 'Action completed');
      if (action === 'node.profile') await loadNodes();
    } catch (error) { showMessage(error.message, true); }
    finally { clearPassword(); }
  });
}

document.querySelector('#refresh').addEventListener('click', loadNodes);
loadNodes();
