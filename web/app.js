let authMode = 'login';
let token = localStorage.getItem('jwt_token');
let socket = null;

// Ініціалізація карти OpenStreetMap (центр — Львів)
const map = L.map('map').setView([49.8397, 24.0297], 13);
L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
  maxZoom: 19,
  attribution: '&copy; OpenStreetMap contributors'
}).addTo(map);

// Шари та стани карти
const deviceMarkers = {};       // device_id -> L.Marker
let historyPolyline = null;     // L.Polyline для історії маршруту
const geofenceLayers = L.layerGroup().addTo(map);

// Стан малювання нової геозони
let isDrawingZone = false;
let draftPoints = [];
let draftMarkers = [];
let draftPolygon = null;

// --- Авторизація ---

function switchAuthTab(mode) {
  authMode = mode;
  document.getElementById('tab-login').classList.toggle('active', mode === 'login');
  document.getElementById('tab-register').classList.toggle('active', mode === 'register');
  document.getElementById('auth-name').style.display = mode === 'register' ? 'block' : 'none';
  document.getElementById('auth-submit').textContent = mode === 'register' ? 'Зареєструватися' : 'Увійти';
  document.getElementById('auth-error').textContent = '';
}

document.getElementById('auth-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const email = document.getElementById('auth-email').value.trim();
  const password = document.getElementById('auth-password').value;
  const fullName = document.getElementById('auth-name').value.trim();

  const endpoint = authMode === 'register' ? '/api/auth/register' : '/api/auth/login';
  const payload = authMode === 'register' ? { email, password, full_name: fullName } : { email, password };

  try {
    const res = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Помилка авторизації');

    token = data.token;
    localStorage.setItem('jwt_token', token);
    localStorage.setItem('user_name', data.user.full_name);
    initDashboard();
  } catch (err) {
    document.getElementById('auth-error').textContent = err.message;
  }
});

function logout() {
  localStorage.removeItem('jwt_token');
  localStorage.removeItem('user_name');
  if (socket) socket.close();
  location.reload();
}

async function apiFetch(url, options = {}) {
  const res = await fetch(url, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      'Authorization': `Bearer ${token}`,
      ...(options.headers || {})
    }
  });
  if (res.status === 401) {
    logout();
    throw new Error('Сесія завершена');
  }
  return res;
}

// --- Ініціалізація дашборду ---

async function initDashboard() {
  if (!token) return;
  document.getElementById('auth-overlay').style.display = 'none';
  document.getElementById('user-name').textContent = localStorage.getItem('user_name') || 'Користувач';

  await Promise.all([loadDevices(), loadGeofences(), loadAlerts()]);
  connectWebSocket();
}

// --- WebSocket у реальному часі ---

function connectWebSocket() {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  socket = new WebSocket(`${proto}//${location.host}/api/ws?token=${encodeURIComponent(token)}`);

  const statusEl = document.getElementById('ws-status');
  socket.onopen = () => {
    statusEl.textContent = 'WS: підключено (live)';
    statusEl.style.color = '#4ade80';
  };

  socket.onmessage = (event) => {
    const msg = JSON.parse(event.data);
    if (msg.type === 'location_update') {
      updateDeviceOnMap(msg);
      if (msg.alerts && msg.alerts.length > 0) {
        loadAlerts();
        const alertText = msg.alerts.map(a => `${msg.device_name}: ${a.event_type} (${a.geofence_name})`).join(' | ');
        showBanner(`Сповіщення геозони: ${alertText}`);
      }
    }
  };

  socket.onclose = () => {
    statusEl.textContent = 'WS: перепідключення...';
    statusEl.style.color = '#facc15';
    setTimeout(connectWebSocket, 3000);
  };
}

function updateDeviceOnMap(data) {
  const pos = [data.latitude, data.longitude];
  const speedKmh = (data.speed * 3.6).toFixed(1);
  const batteryText = data.battery_level !== undefined && data.battery_level !== null ? `${data.battery_level}%` : 'н/д';
  const timeStr = new Date(data.recorded_at).toLocaleTimeString();

  const popupHtml = `
    <strong>${data.device_name}</strong><br/>
    Швидкість: ${speedKmh} км/год<br/>
    Батарея: ${batteryText}<br/>
    Оновлено: ${timeStr}
  `;

  if (deviceMarkers[data.device_id]) {
    deviceMarkers[data.device_id].setLatLng(pos).setPopupContent(popupHtml);
  } else {
    deviceMarkers[data.device_id] = L.marker(pos).addTo(map).bindPopup(popupHtml).openPopup();
    map.setView(pos, 15);
  }
}

// --- Пристрої та історія маршрутів ---

document.getElementById('device-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const name = document.getElementById('dev-name').value.trim();
  const device_type = document.getElementById('dev-type').value;

  const res = await apiFetch('/api/devices', {
    method: 'POST',
    body: JSON.stringify({ name, device_type })
  });
  if (res.ok) {
    document.getElementById('dev-name').value = '';
    loadDevices();
  }
});

async function loadDevices() {
  const res = await apiFetch('/api/devices');
  const devices = await res.json();
  const container = document.getElementById('devices-list');
  container.innerHTML = '';

  devices.forEach(dev => {
    const trackerUrl = `${location.origin}/web/tracker.html?token=${dev.api_token}`;
    const card = document.createElement('div');
    card.className = 'item-card';
    card.innerHTML = `
      <div style="display:flex; justify-content:space-between;">
        <strong>${dev.name}</strong>
        <span style="color:#94a3b8;">${dev.device_type}</span>
      </div>
      <code class="token-box">${dev.api_token}</code>
      <div class="actions-row">
        <button class="btn btn-sm" onclick="loadHistory(${dev.id}, '${dev.name}')">Маршрут 24г</button>
        <a href="${trackerUrl}" target="_blank" style="color:#38bdf8; font-size:12px; align-self:center;">Відкрити трекер</a>
        <button class="btn btn-danger" onclick="deleteDevice(${dev.id})">Видалити</button>
      </div>
    `;
    container.appendChild(card);
  });
}

async function deleteDevice(id) {
  await apiFetch(`/api/devices/${id}`, { method: 'DELETE' });
  if (deviceMarkers[id]) {
    map.removeLayer(deviceMarkers[id]);
    delete deviceMarkers[id];
  }
  loadDevices();
}

async function loadHistory(deviceId, deviceName) {
  const res = await apiFetch(`/api/devices/${deviceId}/history`);
  const data = await res.json();

  if (historyPolyline) {
    map.removeLayer(historyPolyline);
  }

  if (!data.points || data.points.length === 0) {
    showBanner(`Для "${deviceName}" немає збережених точок за останні 24 години.`);
    return;
  }

  const latLngs = data.points.map(p => [p.latitude, p.longitude]);
  historyPolyline = L.polyline(latLngs, { color: '#3b82f6', weight: 4 }).addTo(map);
  map.fitBounds(historyPolyline.getBounds(), { padding: [30, 30] });

  const km = (data.total_distance_meters / 1000).toFixed(2);
  showBanner(`Маршрут "${deviceName}": ${km} км (${data.points_count} точок)`);
}

// --- Геозони (малювання полігону на карті) ---

function toggleDrawGeofence() {
  isDrawingZone = true;
  draftPoints = [];
  document.getElementById('draw-zone-btn').style.display = 'none';
  document.getElementById('zone-save-box').style.display = 'block';
}

function cancelDrawGeofence() {
  isDrawingZone = false;
  draftPoints = [];
  draftMarkers.forEach(m => map.removeLayer(m));
  draftMarkers = [];
  if (draftPolygon) {
    map.removeLayer(draftPolygon);
    draftPolygon = null;
  }
  document.getElementById('draw-zone-btn').style.display = 'block';
  document.getElementById('zone-save-box').style.display = 'none';
}

map.on('click', (e) => {
  if (!isDrawingZone) return;
  const { lat, lng } = e.latlng;
  draftPoints.push([lat, lng]);

  const marker = L.circleMarker([lat, lng], { radius: 5, color: '#f59e0b' }).addTo(map);
  draftMarkers.push(marker);

  if (draftPolygon) map.removeLayer(draftPolygon);
  if (draftPoints.length >= 2) {
    draftPolygon = L.polygon(draftPoints, { color: '#f59e0b', dashArray: '5, 5' }).addTo(map);
  }
});

async function saveGeofence() {
  const name = document.getElementById('zone-name').value.trim();
  if (!name || draftPoints.length < 3) {
    alert('Вкажіть назву зони та поставте мінімум 3 точки на карті.');
    return;
  }

  const res = await apiFetch('/api/geofences', {
    method: 'POST',
    body: JSON.stringify({ name, coordinates: draftPoints })
  });

  if (res.ok) {
    document.getElementById('zone-name').value = '';
    cancelDrawGeofence();
    loadGeofences();
  }
}

async function loadGeofences() {
  const res = await apiFetch('/api/geofences');
  const zones = await res.json();

  geofenceLayers.clearLayers();
  const listEl = document.getElementById('geofences-list');
  listEl.innerHTML = '';

  zones.forEach(z => {
    L.geoJSON(z.geojson, {
      style: { color: '#10b981', weight: 2, fillOpacity: 0.15 }
    }).bindPopup(`Геозона: <strong>${z.name}</strong>`).addTo(geofenceLayers);

    const div = document.createElement('div');
    div.className = 'item-card';
    div.textContent = z.name;
    listEl.appendChild(div);
  });
}

// --- Сповіщення ---

async function loadAlerts() {
  const res = await apiFetch('/api/alerts');
  const alerts = await res.json();
  const listEl = document.getElementById('alerts-list');

  if (!alerts || alerts.length === 0) {
    listEl.innerHTML = 'Подій ще немає';
    return;
  }

  listEl.innerHTML = alerts.slice(0, 10).map(a => {
    const cls = a.event_type === 'ENTER' ? 'badge-enter' : 'badge-exit';
    const time = new Date(a.created_at).toLocaleTimeString();
    return `
      <div style="padding:6px 0; border-bottom:1px solid #1e293b;">
        <span class="badge ${cls}">${a.event_type}</span>
        <strong>${a.device_name}</strong> → ${a.geofence_name}
        <span style="color:#64748b; float:right;">${time}</span>
      </div>
    `;
  }).join('');
}

function showBanner(text) {
  const banner = document.getElementById('status-banner');
  banner.textContent = text;
  banner.style.display = 'block';
  setTimeout(() => { banner.style.display = 'none'; }, 6000);
}

initDashboard();