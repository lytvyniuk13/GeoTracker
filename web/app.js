let authMode = 'login';
let token = localStorage.getItem('jwt_token');
let socket = null;

// Стан даних
let devicesCache = [];
let geofencesCache = [];
let selectedRoutesDevice = null;
let activeRenderedRouteId = null;

// Стан прямої передачі GPS з поточного браузера ("Цей пристрій")
let gpsWatchId = null;
let gpsWakeLock = null;
let isSharingThisDeviceGPS = false;

// Карта OpenStreetMap
const map = L.map('map', { zoomControl: false }).setView([49.8397, 24.0297], 13);
L.control.zoom({ position: 'topright' }).addTo(map);
L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
  maxZoom: 19,
  attribution: '&copy; OpenStreetMap contributors'
}).addTo(map);

const realDeviceIcon = L.divIcon({
  className: '',
  html: '<div class="real-device-pin"></div>',
  iconSize: [22, 22],
  iconAnchor: [11, 11],
  popupAnchor: [0, -12]
});

const deviceMarkers = {};
const geofenceLayersMap = {};
const geofenceLayerGroup = L.layerGroup().addTo(map);
const routeLayerGroup = L.layerGroup().addTo(map);

let isDrawingGeofence = false;
let editingGeofenceId = null;
let draftPoints = [];
let draftVertexMarkers = [];
let draftPolygonLayer = null;
let renamingRouteId = null;
let renamingDeviceId = null;

// --- Згортання бічної панелі та навігація ---

function toggleSidebar() {
  const sidebar = document.getElementById('sidebar');
  const btn = document.getElementById('sidebar-toggle');
  sidebar.classList.toggle('collapsed');
  btn.textContent = sidebar.classList.contains('collapsed') ? '▶ Панель' : '◀ Панель';
  setTimeout(() => map.invalidateSize(), 260);
}

function collapseSidebarOnMobile() {
  if (window.innerWidth <= 768) {
    const sidebar = document.getElementById('sidebar');
    if (!sidebar.classList.contains('collapsed')) {
      toggleSidebar();
    }
  }
}

function switchSidebarTab(tab) {
  ['devices', 'geofences', 'alerts'].forEach(t => {
    document.getElementById(`nav-${t}`).classList.toggle('active', t === tab);
    document.getElementById(`pane-${t}`).classList.toggle('active', t === tab);
  });
}

function openModal(id) { document.getElementById(id).classList.add('open'); }
function closeModal(id) { document.getElementById(id).classList.remove('open'); }

function showConfirmModal(title, text, onConfirm) {
  document.getElementById('confirm-title').textContent = title;
  document.getElementById('confirm-text').textContent = text;
  const yesBtn = document.getElementById('confirm-yes-btn');
  yesBtn.onclick = async () => {
    closeModal('confirm-modal');
    await onConfirm();
  };
  openModal('confirm-modal');
}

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
  stopThisDeviceGPS();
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

// --- Ініціалізація ---

async function initDashboard() {
  if (!token) return;
  closeModal('auth-overlay');
  document.getElementById('user-name').textContent = localStorage.getItem('user_name') || 'Користувач';
  await Promise.all([loadDevices(), loadGeofences(), loadAlerts()]);
  connectWebSocket();
}

// --- WebSocket ---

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
      updateDeviceMarker(msg.device_id, msg.device_name, msg.latitude, msg.longitude, msg.speed, msg.accuracy, msg.battery_level, msg.recorded_at);

      const dev = devicesCache.find(d => d.id === msg.device_id);
      if (dev) {
        dev.last_latitude = msg.latitude;
        dev.last_longitude = msg.longitude;
        dev.last_speed = msg.speed;
        dev.last_accuracy = msg.accuracy;
        dev.last_battery = msg.battery_level;
      }

      if (msg.active_route_id && activeRenderedRouteId === msg.active_route_id) {
        renderRouteOnMap(msg.active_route_id, false);
      }
    }

    if (msg.type === 'device_connected') {
      loadDevices();
      showBanner(`До вашого пристрою «${msg.device_name}» підключилися для відстеження`);
    }

    if (msg.alerts && msg.alerts.length > 0) {
      loadAlerts();
      loadDevices();
      if (selectedRoutesDevice) loadDeviceRoutes(selectedRoutesDevice.id);
      showBanner(msg.alerts.map(a => a.message).join(' | '));
    }
  };

  socket.onclose = () => {
    statusEl.textContent = 'WS: перепідключення...';
    statusEl.style.color = '#facc15';
    setTimeout(connectWebSocket, 3000);
  };
}

function updateDeviceMarker(deviceId, deviceName, lat, lon, speed, accuracy, battery, recordedAt) {
  if (lat === null || lat === undefined || lon === null || lon === undefined) return;
  const pos = [lat, lon];
  const speedKmh = ((speed || 0) * 3.6).toFixed(1);
  const accStr = accuracy !== null && accuracy !== undefined ? `${Math.round(accuracy)} м` : 'н/д';
  const batStr = battery !== null && battery !== undefined ? `${battery}%` : 'н/д';
  const timeStr = recordedAt ? new Date(recordedAt).toLocaleTimeString() : 'щойно';

  const popupHtml = `
    <strong>${deviceName}</strong><br/>
    Широта: ${Number(lat).toFixed(6)}<br/>
    Довгота: ${Number(lon).toFixed(6)}<br/>
    Точність: ${accStr}<br/>
    Швидкість: ${speedKmh} км/год<br/>
    Батарея: ${batStr}<br/>
    Оновлено: ${timeStr}
  `;

  if (deviceMarkers[deviceId]) {
    deviceMarkers[deviceId].setLatLng(pos).setPopupContent(popupHtml);
  } else {
    deviceMarkers[deviceId] = L.marker(pos, { icon: realDeviceIcon }).addTo(map).bindPopup(popupHtml);
  }
}

// --- Автовизначення пристрою та модальне вікно додавання / підключення ---

function detectCurrentDeviceInfo() {
  const ua = navigator.userAgent || '';
  const isTouch = navigator.maxTouchPoints > 1;
  let deviceType = 'desktop';
  let typeLabel = 'ПК';

  if (/iPhone|Android.*Mobile|Windows Phone/i.test(ua)) {
    deviceType = 'phone';
    typeLabel = 'Смартфон';
  } else if (/iPad|Android/i.test(ua) && isTouch) {
    deviceType = 'tablet';
    typeLabel = 'Планшет';
  } else if (/Macintosh|Windows|Linux/i.test(ua) && isTouch) {
    deviceType = 'laptop';
    typeLabel = 'Ноутбук';
  }

  let os = 'Невідома ОС';
  if (/Windows/i.test(ua)) os = 'Windows';
  else if (/Android/i.test(ua)) os = 'Android';
  else if (/iPhone|iPad/i.test(ua)) os = 'iOS';
  else if (/Mac OS/i.test(ua)) os = 'macOS';
  else if (/Linux/i.test(ua)) os = 'Linux';

  let browser = 'Браузер';
  if (/Edg\//i.test(ua)) browser = 'Edge';
  else if (/Chrome\//i.test(ua)) browser = 'Chrome';
  else if (/Firefox\//i.test(ua)) browser = 'Firefox';
  else if (/Safari\//i.test(ua)) browser = 'Safari';

  return {
    deviceType,
    typeLabel,
    osBrowser: `${os} · ${browser}`,
    suggestedName: `${typeLabel} (${os})`
  };
}

let createDeviceMode = 'this';

function openAddDeviceModal() {
  document.getElementById('add-device-error').textContent = '';
  const detected = detectCurrentDeviceInfo();
  document.getElementById('detected-type-label').textContent = detected.typeLabel;
  document.getElementById('detected-os-label').textContent = detected.osBrowser;
  document.getElementById('this-device-name').value = detected.suggestedName;
  document.getElementById('connect-device-token').value = '';
  document.getElementById('connect-device-name').value = '';
  selectDeviceMode('this');
  openModal('add-device-modal');
}

function selectDeviceMode(mode) {
  createDeviceMode = mode;
  document.getElementById('dev-mode-this').classList.toggle('active', mode === 'this');
  document.getElementById('dev-mode-connect').classList.toggle('active', mode === 'connect');
  document.getElementById('this-device-panel').style.display = mode === 'this' ? 'block' : 'none';
  document.getElementById('connect-device-panel').style.display = mode === 'connect' ? 'block' : 'none';
  document.getElementById('submit-device-btn').textContent = mode === 'this' ? 'Створити' : "Під'єднати";
  document.getElementById('add-device-error').textContent = '';
}

async function submitCreateDevice() {
  const errEl = document.getElementById('add-device-error');
  errEl.textContent = '';

  let url, payload;
  if (createDeviceMode === 'this') {
    const currentClientUID = getOrCreateClientUID();
    const existingLocalToken = localStorage.getItem('this_device_token');

    const alreadyCreatedOnThisGadget = devicesCache.some(d =>
      !d.is_connected && (
        (d.client_uid && d.client_uid === currentClientUID) ||
        (!d.client_uid && existingLocalToken && d.api_token === existingLocalToken)
      )
    );

    if (alreadyCreatedOnThisGadget) {
      errEl.textContent = 'Цей фізичний пристрій вже зареєстровано у вашому акаунті.';
      return;
    }

    const detected = detectCurrentDeviceInfo();
    const name = document.getElementById('this-device-name').value.trim();
    if (!name) { errEl.textContent = 'Вкажіть назву пристрою'; return; }
    url = '/api/devices';
    payload = {
      name,
      device_type: detected.deviceType,
      is_this_device: true,
      client_uid: currentClientUID
    };
  } else {
    const api_token = document.getElementById('connect-device-token').value.trim().toUpperCase();
    const name = document.getElementById('connect-device-name').value.trim();
    if (!api_token) { errEl.textContent = 'Введіть токен пристрою'; return; }
    url = '/api/devices/connect';
    payload = { api_token, name };
  }

  const res = await apiFetch(url, {
    method: 'POST',
    body: JSON.stringify(payload)
  });
  const data = await res.json();

  if (!res.ok) {
    errEl.textContent = data.error || 'Помилка додавання пристрою';
    return;
  }

  if (createDeviceMode === 'this') {
    localStorage.setItem('this_device_token', data.api_token);
  }

  closeModal('add-device-modal');
  await loadDevices();
}

async function copyTokenText(tokenText, btnEl) {
  try {
    await navigator.clipboard.writeText(tokenText);
  } catch {
    const tmp = document.createElement('input');
    tmp.value = tokenText;
    document.body.appendChild(tmp);
    tmp.select();
    document.execCommand('copy');
    document.body.removeChild(tmp);
  }
  const orig = btnEl.textContent;
  btnEl.textContent = 'Скопійовано ✓';
  setTimeout(() => { btnEl.textContent = orig; }, 1500);
}

// --- Створення унікального ідентифікатора для фізичного пристрою (для "Цього пристрою") ---
function getOrCreateClientUID() {
  let uid = localStorage.getItem('device_client_uid');
  if (!uid) {
    uid = (typeof crypto !== 'undefined' && crypto.randomUUID)
      ? crypto.randomUUID()
      : 'dev-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10);
    localStorage.setItem('device_client_uid', uid);
  }
  return uid;
}

// --- Передача GPS прямо з "Цього пристрою" у головному вікні ---

async function toggleThisDeviceGPS(deviceToken) {
  if (isSharingThisDeviceGPS) {
    stopThisDeviceGPS();
    await loadDevices();
    return;
  }

  if (!navigator.geolocation) {
    showBanner('Ваш браузер не підтримує Geolocation API');
    return;
  }

  if ('wakeLock' in navigator) {
    try { gpsWakeLock = await navigator.wakeLock.request('screen'); } catch {}
  }

  isSharingThisDeviceGPS = true;
  await loadDevices();
  showBanner('Отримання сигналу GPS з цього пристрою...');

  gpsWatchId = navigator.geolocation.watchPosition(
    async (pos) => {
      let battery_level = null;
      if (navigator.getBattery) {
        try {
          const b = await navigator.getBattery();
          battery_level = Math.round(b.level * 100);
        } catch {}
      }

      await fetch('/api/locations', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Device-Token': deviceToken
        },
        body: JSON.stringify({
          latitude: pos.coords.latitude,
          longitude: pos.coords.longitude,
          speed: pos.coords.speed || 0,
          accuracy: pos.coords.accuracy || 10,
          battery_level
        })
      });
    },
    (err) => {
      showBanner(`Помилка GPS (${err.code}): ${err.message}`);
    },
    { enableHighAccuracy: true, maximumAge: 2000, timeout: 10000 }
  );
}

function stopThisDeviceGPS() {
  if (gpsWatchId !== null) {
    navigator.geolocation.clearWatch(gpsWatchId);
    gpsWatchId = null;
  }
  if (gpsWakeLock !== null) {
    gpsWakeLock.release();
    gpsWakeLock = null;
  }
  isSharingThisDeviceGPS = false;
}

// --- Список пристроїв, теги, запис маршрутів, навігація на карті ---

async function loadDevices() {
  const res = await apiFetch('/api/devices');
  devicesCache = await res.json();

  const container = document.getElementById('devices-list');
  container.innerHTML = '';

  if (devicesCache.length === 0) {
    container.innerHTML = '<div style="font-size:13px; color:#64748b;">Пристроїв ще немає</div>';
    return;
  }

  const typeNames = { phone: 'Смартфон', tablet: 'Планшет', laptop: 'Ноутбук', desktop: 'ПК' };
  const localThisToken = localStorage.getItem('this_device_token');
  const currentClientUID = getOrCreateClientUID();

  devicesCache.forEach(dev => {
    if (dev.last_latitude !== null && dev.last_longitude !== null) {
      updateDeviceMarker(dev.id, dev.name, dev.last_latitude, dev.last_longitude, dev.last_speed, dev.last_accuracy, dev.last_battery, dev.last_seen_at);
    }

    const isCurrentBrowserDevice = !dev.is_connected && (
      (dev.client_uid && dev.client_uid === currentClientUID) ||
      (!dev.client_uid && localThisToken && dev.api_token === localThisToken)
    );
    
    const isWatchingTarget = dev.is_connected || (!isCurrentBrowserDevice);
    const isWatchedByOthers = Array.isArray(dev.watchers) && dev.watchers.length > 0;
    const isRecording = Boolean(dev.active_route_id);

    const card = document.createElement('div');
    card.className = 'item-card';
    card.onclick = () => focusDeviceOnMap(dev);

    card.innerHTML = `
      <div style="display:flex; justify-content:space-between; align-items:center; gap:6px;">
        <div style="display:flex; align-items:center; gap:4px; min-width:0;">
          <strong style="overflow:hidden; text-overflow:ellipsis;">${dev.name}</strong>
          <button class="icon-edit-btn" title="Перейменувати пристрій" onclick="event.stopPropagation(); openRenameDeviceModal(${dev.id}, '${escapeHtml(dev.name)}')">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/>
              <path d="m15 5 4 4"/>
            </svg>
          </button>
        </div>
        <span style="color:#94a3b8; font-size:12px; white-space:nowrap;">${typeNames[dev.device_type] || dev.device_type}</span>
      </div>

      <div class="tags-row">
        ${isCurrentBrowserDevice ? '<span class="pill pill-blue">Цей пристрій</span>' : ''}
        ${isWatchingTarget ? '<span class="pill pill-watching">Відстежує цей пристрій</span>' : ''}
        ${isWatchedByOthers ? `<span class="pill pill-watched-by" title="Підключилися: ${escapeHtml(dev.watchers.join(', '))}">Відстежує вас (${dev.watchers.length})</span>` : ''}
        ${isRecording ? '<span class="pill pill-rec">● Запис</span>' : ''}
      </div>

      <div class="token-row" onclick="event.stopPropagation()">
        <code class="token-box">${dev.api_token}</code>
        <button class="btn btn-secondary btn-sm" onclick="copyTokenText('${dev.api_token}', this)">Копіювати</button>
      </div>

      <div class="actions-row" onclick="event.stopPropagation()">
        ${isCurrentBrowserDevice
          ? `<button class="btn ${isSharingThisDeviceGPS ? 'btn-danger' : 'btn-sm'}" onclick="toggleThisDeviceGPS('${dev.api_token}')">${isSharingThisDeviceGPS ? 'Зупинити GPS' : 'Передавати GPS'}</button>`
          : ''
        }
        ${isRecording
          ? `<button class="btn btn-danger btn-sm" onclick="toggleRouteRecording(${dev.id}, true)">Зупинити маршрут</button>`
          : `<button class="btn btn-success btn-sm" onclick="toggleRouteRecording(${dev.id}, false)">Почати маршрут</button>`
        }
        <button class="btn btn-secondary btn-sm" onclick="openDeviceRoutes(${dev.id}, '${escapeHtml(dev.name)}')">Історія маршрутів</button>
        <button class="btn btn-danger btn-sm" onclick="confirmDeleteDevice(${dev.id}, '${escapeHtml(dev.name)}', ${dev.is_connected})">${dev.is_connected ? "Від'єднати" : 'Видалити'}</button>
      </div>
    `;
    container.appendChild(card);
  });
  populateAlertsDeviceFilter();
}

function focusDeviceOnMap(dev) {
  collapseSidebarOnMobile();
  if (dev.last_latitude !== null && dev.last_longitude !== null) {
    map.flyTo([dev.last_latitude, dev.last_longitude], 16);
    if (deviceMarkers[dev.id]) {
      deviceMarkers[dev.id].openPopup();
    }
  } else {
    showBanner(`Пристрій «${dev.name}» ще не передав жодної координати.`);
  }
}

async function toggleRouteRecording(deviceId, isCurrentlyRecording) {
  const action = isCurrentlyRecording ? 'stop' : 'start';
  const res = await apiFetch(`/api/devices/${deviceId}/routes/${action}`, { method: 'POST' });
  const data = await res.json();
  if (!res.ok) {
    showBanner(data.error || 'Помилка керування записом маршруту');
    return;
  }
  if (!isCurrentlyRecording && data.id) {
    activeRenderedRouteId = data.id;
  }
  await loadDevices();
  if (selectedRoutesDevice && selectedRoutesDevice.id === deviceId) {
    await loadDeviceRoutes(deviceId);
  }
}

function confirmDeleteDevice(id, name, isConnected) {
  const title = isConnected ? "Від'єднати пристрій?" : 'Видалити пристрій?';
  const text = isConnected
    ? `Ви дійсно хочете від'єднати пристрій «${name}» від вашого списку спостереження?`
    : `Ви дійсно хочете видалити пристрій «${name}»? Усі його збережені маршрути та координати також будуть видалені назавжди.`;

  showConfirmModal(title, text, async () => {
    const target = devicesCache.find(d => d.id === id);
    if (target && target.api_token === localStorage.getItem('this_device_token')) {
      stopThisDeviceGPS();
      localStorage.removeItem('this_device_token');
    }
    await apiFetch(`/api/devices/${id}`, { method: 'DELETE' });
    if (deviceMarkers[id]) {
      map.removeLayer(deviceMarkers[id]);
      delete deviceMarkers[id];
    }
    if (selectedRoutesDevice && selectedRoutesDevice.id === id) {
      closeRoutesPanel();
    }
    await loadDevices();
  });
}

function openRenameDeviceModal(deviceId, currentName) {
  renamingDeviceId = deviceId;
  document.getElementById('rename-device-input').value = currentName;
  openModal('rename-device-modal');
}

async function submitRenameDevice() {
  const name = document.getElementById('rename-device-input').value.trim();
  if (!name || !renamingDeviceId) return;

  const res = await apiFetch(`/api/devices/${renamingDeviceId}`, {
    method: 'PATCH',
    body: JSON.stringify({ name })
  });
  if (!res.ok) {
    const data = await res.json();
    showBanner(data.error || 'Не вдалося перейменувати пристрій');
    return;
  }

  if (selectedRoutesDevice && selectedRoutesDevice.id === renamingDeviceId) {
    selectedRoutesDevice.name = name;
    document.getElementById('routes-device-title').textContent = name;
  }

  closeModal('rename-device-modal');
  await loadDevices();
}

function populateAlertsDeviceFilter() {
  const selectEl = document.getElementById('alerts-device-filter');
  if (!selectEl) return;
  const previousValue = selectEl.value || 'all';

  selectEl.innerHTML = '<option value="all">Усі пристрої</option>';
  devicesCache.forEach(dev => {
    const opt = document.createElement('option');
    opt.value = String(dev.id);
    opt.textContent = dev.name;
    selectEl.appendChild(opt);
  });

  if (Array.from(selectEl.options).some(o => o.value === previousValue)) {
    selectEl.value = previousValue;
  } else {
    selectEl.value = 'all';
  }
}

// --- Історія маршрутів пристрою ---

async function openDeviceRoutes(deviceId, deviceName) {
  selectedRoutesDevice = { id: deviceId, name: deviceName };
  document.getElementById('routes-device-title').textContent = deviceName;
  document.getElementById('device-routes-panel').style.display = 'block';
  await loadDeviceRoutes(deviceId);
}

function closeRoutesPanel() {
  selectedRoutesDevice = null;
  activeRenderedRouteId = null;
  routeLayerGroup.clearLayers();
  document.getElementById('device-routes-panel').style.display = 'none';
}

async function loadDeviceRoutes(deviceId) {
  const res = await apiFetch(`/api/devices/${deviceId}/routes`);
  const routes = await res.json();
  const listEl = document.getElementById('device-routes-list');
  listEl.innerHTML = '';

  if (routes.length === 0) {
    listEl.innerHTML = '<div style="font-size:13px; color:#64748b;">Збережених маршрутів ще немає</div>';
    return;
  }

  routes.forEach(rt => {
    const km = (rt.distance_meters / 1000).toFixed(2);
    const avgKmh = (rt.avg_speed * 3.6).toFixed(1);
    const startDate = new Date(rt.started_at).toLocaleString();

    const card = document.createElement('div');
    card.className = 'item-card';
    card.innerHTML = `
      <div style="display:flex; justify-content:space-between; align-items:center;">
        <strong>${rt.name}</strong>
        ${rt.status === 'recording' ? '<span class="pill pill-rec">Запис</span>' : '<span style="font-size:11px; color:#94a3b8;">Завершено</span>'}
      </div>
      <div style="font-size:12px; color:#94a3b8; margin-top:4px;">
        Початок: ${startDate}<br/>
        Дистанція: <strong style="color:#f8fafc;">${km} км</strong> · Сер. швидкість: <strong style="color:#f8fafc;">${avgKmh} км/год</strong> · Точок: ${rt.points_count}
      </div>
      <div class="actions-row">
        <button class="btn btn-sm" onclick="renderRouteOnMap(${rt.id}, true)">На карті</button>
        <button class="btn btn-secondary btn-sm" onclick="openRenameRouteModal(${rt.id}, '${escapeHtml(rt.name)}')">Перейменувати</button>
        <button class="btn btn-danger btn-sm" onclick="confirmDeleteRoute(${rt.id}, '${escapeHtml(rt.name)}')">Видалити</button>
      </div>
    `;
    listEl.appendChild(card);
  });
}

async function renderRouteOnMap(routeId, fitBounds = true) {
if (fitBounds) {
    collapseSidebarOnMobile();
  }
  activeRenderedRouteId = routeId;
  const res = await apiFetch(`/api/routes/${routeId}`);
  if (!res.ok) return;
  const data = await res.json();

  routeLayerGroup.clearLayers();
  const pts = data.points || [];
  if (pts.length === 0) {
    showBanner('У цьому маршруті ще немає зафіксованих GPS-точок.');
    return;
  }

  const latLngs = pts.map(p => [p.latitude, p.longitude]);
  const polyline = L.polyline(latLngs, { color: '#3b82f6', weight: 5, opacity: 0.85 }).addTo(routeLayerGroup);

  const inspectMarker = L.circleMarker(latLngs[0], {
    radius: 7, color: '#ffffff', fillColor: '#f59e0b', fillOpacity: 1, weight: 2
  });

  polyline.on('click', (e) => {
    L.DomEvent.stopPropagation(e);
    let bestIdx = 0;
    let bestDist = Infinity;
    pts.forEach((p, idx) => {
      const d = map.distance(e.latlng, [p.latitude, p.longitude]);
      if (d < bestDist) {
        bestDist = d;
        bestIdx = idx;
      }
    });

    const p = pts[bestIdx];
    const spdKmh = ((p.speed || 0) * 3.6).toFixed(1);
    const accStr = p.accuracy !== null && p.accuracy !== undefined ? `${Math.round(p.accuracy)} м` : 'н/д';
    const batStr = p.battery_level !== null && p.battery_level !== undefined ? `${p.battery_level}%` : 'н/д';

    inspectMarker.setLatLng([p.latitude, p.longitude]).addTo(routeLayerGroup);
    inspectMarker.bindPopup(`
      <strong>Пакет №${bestIdx + 1} із ${pts.length}</strong><br/>
      Час: ${new Date(p.recorded_at).toLocaleTimeString()}<br/>
      Координати: ${p.latitude.toFixed(6)}, ${p.longitude.toFixed(6)}<br/>
      Швидкість: ${spdKmh} км/год<br/>
      Точність: ${accStr} · Батарея: ${batStr}
    `).openPopup();
  });

  const startIcon = L.divIcon({
    className: '',
    html: '<div class="route-end-badge" style="background:#059669;">Старт</div>',
    iconSize: [44, 20],
    iconAnchor: [22, 10]
  });
  L.marker(latLngs[0], { icon: startIcon }).addTo(routeLayerGroup)
    .bindPopup(`<strong>Старт маршруту</strong><br/>${new Date(pts[0].recorded_at).toLocaleString()}`);

  if (latLngs.length > 1) {
    const endPt = pts[pts.length - 1];
    const endLabel = data.route.status === 'recording' ? 'Зараз' : 'Кінець';
    const endIcon = L.divIcon({
      className: '',
      html: `<div class="route-end-badge" style="background:#dc2626;">${endLabel}</div>`,
      iconSize: [46, 20],
      iconAnchor: [23, 10]
    });
    L.marker(latLngs[latLngs.length - 1], { icon: endIcon }).addTo(routeLayerGroup)
      .bindPopup(`<strong>${endLabel} маршруту</strong><br/>${new Date(endPt.recorded_at).toLocaleString()}`);
  }

  if (fitBounds) {
    map.fitBounds(polyline.getBounds(), { padding: [45, 45] });
  }
}

function openRenameRouteModal(routeId, currentName) {
  renamingRouteId = routeId;
  document.getElementById('rename-route-input').value = currentName;
  openModal('rename-route-modal');
}

async function submitRenameRoute() {
  const name = document.getElementById('rename-route-input').value.trim();
  if (!name || !renamingRouteId) return;
  await apiFetch(`/api/routes/${renamingRouteId}`, {
    method: 'PATCH',
    body: JSON.stringify({ name })
  });
  closeModal('rename-route-modal');
  if (selectedRoutesDevice) await loadDeviceRoutes(selectedRoutesDevice.id);
}

function confirmDeleteRoute(routeId, name) {
  showConfirmModal(
    'Видалити маршрут?',
    `Ви дійсно хочете видалити маршрут «${name}»?`,
    async () => {
      await apiFetch(`/api/routes/${routeId}`, { method: 'DELETE' });
      if (activeRenderedRouteId === routeId) {
        routeLayerGroup.clearLayers();
        activeRenderedRouteId = null;
      }
      if (selectedRoutesDevice) await loadDeviceRoutes(selectedRoutesDevice.id);
    }
  );
}

// --- Геозони ---

function startCreateGeofence() {
  editingGeofenceId = null;
  beginMapPolygonDrawing();
}

function startRedrawExistingGeofence() {
  closeModal('geofence-modal');
  beginMapPolygonDrawing();
}

function beginMapPolygonDrawing() {
  collapseSidebarOnMobile();
  isDrawingGeofence = true;
  draftPoints = [];
  clearDraftLayers();
  updateDrawToolbarHint();
  document.getElementById('zone-draw-toolbar').style.display = 'flex';
}

function cancelGeofenceDrawing() {
  isDrawingGeofence = false;
  editingGeofenceId = null;
  draftPoints = [];
  clearDraftLayers();
  document.getElementById('zone-draw-toolbar').style.display = 'none';
}

function clearDraftLayers() {
  draftVertexMarkers.forEach(m => map.removeLayer(m));
  draftVertexMarkers = [];
  if (draftPolygonLayer) {
    map.removeLayer(draftPolygonLayer);
    draftPolygonLayer = null;
  }
}

function updateDrawToolbarHint() {
  const count = draftPoints.length;
  document.getElementById('zone-draw-hint').textContent = `Клікайте по карті, щоб додати вершини (${count} / мін. 3)`;
  document.getElementById('confirm-vertices-btn').disabled = count < 3;
}

map.on('click', (e) => {
  if (!isDrawingGeofence) return;
  const { lat, lng } = e.latlng;
  draftPoints.push([lat, lng]);

  const vm = L.circleMarker([lat, lng], { radius: 6, color: '#ffffff', fillColor: '#f59e0b', fillOpacity: 1, weight: 2 }).addTo(map);
  draftVertexMarkers.push(vm);

  if (draftPolygonLayer) map.removeLayer(draftPolygonLayer);
  if (draftPoints.length >= 2) {
    draftPolygonLayer = L.polygon(draftPoints, { color: '#f59e0b', dashArray: '6, 6' }).addTo(map);
  }
  updateDrawToolbarHint();
});

function openSaveGeofenceModal() {
  if (draftPoints.length < 3) return;
  document.getElementById('zone-draw-toolbar').style.display = 'none';
  isDrawingGeofence = false;

  if (editingGeofenceId) {
    document.getElementById('geofence-modal-title').textContent = 'Редагувати геозону';
    document.getElementById('gf-edit-vertices-hint').style.display = 'block';
  } else {
    document.getElementById('geofence-modal-title').textContent = 'Нова геозона';
    document.getElementById('gf-modal-name').value = '';
    document.getElementById('gf-modal-color').value = '#10b981';
    document.getElementById('gf-edit-vertices-hint').style.display = 'none';
  }
  openModal('geofence-modal');
}

function openEditGeofenceModal(zone) {
  editingGeofenceId = zone.id;
  draftPoints = [];
  clearDraftLayers();
  document.getElementById('geofence-modal-title').textContent = 'Редагувати геозону';
  document.getElementById('gf-modal-name').value = zone.name;
  document.getElementById('gf-modal-color').value = zone.color || '#10b981';
  document.getElementById('gf-edit-vertices-hint').style.display = 'block';
  openModal('geofence-modal');
}

function closeGeofenceModal() {
  closeModal('geofence-modal');
  cancelGeofenceDrawing();
}

async function submitGeofenceModal() {
  const name = document.getElementById('gf-modal-name').value.trim();
  const color = document.getElementById('gf-modal-color').value;
  if (!name) {
    alert('Введіть назву геозони');
    return;
  }

  if (editingGeofenceId) {
    const body = { name, color };
    if (draftPoints.length >= 3) {
      body.coordinates = draftPoints;
    }
    await apiFetch(`/api/geofences/${editingGeofenceId}`, {
      method: 'PUT',
      body: JSON.stringify(body)
    });
  } else {
    if (draftPoints.length < 3) return;
    await apiFetch('/api/geofences', {
      method: 'POST',
      body: JSON.stringify({ name, color, coordinates: draftPoints })
    });
  }

  closeGeofenceModal();
  await loadGeofences();
}

async function loadGeofences() {
  const res = await apiFetch('/api/geofences');
  geofencesCache = await res.json();

  geofenceLayerGroup.clearLayers();
  Object.keys(geofenceLayersMap).forEach(k => delete geofenceLayersMap[k]);

  const listEl = document.getElementById('geofences-list');
  listEl.innerHTML = '';

  if (geofencesCache.length === 0) {
    listEl.innerHTML = '<div style="font-size:13px; color:#64748b;">Геозон ще немає</div>';
    return;
  }

  geofencesCache.forEach(z => {
    const zoneColor = z.color || '#10b981';
    const layer = L.geoJSON(z.geojson, {
      style: { color: zoneColor, weight: 2, fillColor: zoneColor, fillOpacity: 0.18 }
    }).bindPopup(`Геозона: <strong>${z.name}</strong>`).addTo(geofenceLayerGroup);

    geofenceLayersMap[z.id] = layer;

    const card = document.createElement('div');
    card.className = 'item-card';
    card.onclick = () => {
      map.fitBounds(layer.getBounds(), { padding: [45, 45] });
      layer.openPopup();
    };

    card.innerHTML = `
      <div style="display:flex; justify-content:space-between; align-items:center;">
        <div style="display:flex; align-items:center; gap:8px;">
          <span style="width:12px; height:12px; border-radius:50%; background:${zoneColor}; display:inline-block;"></span>
          <strong>${z.name}</strong>
        </div>
        <div class="actions-row" style="margin:0;" onclick="event.stopPropagation()">
          <button class="btn btn-secondary btn-sm" onclick='openEditGeofenceModal(${JSON.stringify({ id: z.id, name: z.name, color: zoneColor })})'>Редагувати</button>
          <button class="btn btn-danger btn-sm" onclick="confirmDeleteGeofence(${z.id}, '${escapeHtml(z.name)}')">Видалити</button>
        </div>
      </div>
    `;
    listEl.appendChild(card);
  });
}

function confirmDeleteGeofence(id, name) {
  showConfirmModal(
    'Видалити геозону?',
    `Ви дійсно хочете видалити геозону «${name}»?`,
    async () => {
      await apiFetch(`/api/geofences/${id}`, { method: 'DELETE' });
      await loadGeofences();
    }
  );
}

// --- Сповіщення ---

async function loadAlerts() {
  const filterEl = document.getElementById('alerts-device-filter');
  const selectedDeviceId = filterEl ? filterEl.value : 'all';
  const query = selectedDeviceId && selectedDeviceId !== 'all'
    ? `?device_id=${encodeURIComponent(selectedDeviceId)}`
    : '';

  const res = await apiFetch(`/api/alerts${query}`);
  const alerts = await res.json();
  const listEl = document.getElementById('alerts-list');

  if (!alerts || alerts.length === 0) {
    listEl.innerHTML = 'Подій ще немає';
    return;
  }

  const badgeMap = {
    ENTER: { cls: 'pill-enter', label: 'ВХІД' },
    EXIT: { cls: 'pill-exit', label: 'ВИХІД' },
    ROUTE_STARTED: { cls: 'pill-rstart', label: 'СТАРТ МАРШРУТУ' },
    ROUTE_FINISHED: { cls: 'pill-rstop', label: 'ФІНІШ МАРШРУТУ' }
  };

  listEl.innerHTML = alerts.map(a => {
    const meta = badgeMap[a.event_type] || { cls: 'pill-blue', label: a.event_type };
    const time = new Date(a.created_at).toLocaleString();
    return `
      <div style="padding:8px 0; border-bottom:1px solid #334155;">
        <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:4px;">
          <span class="pill ${meta.cls}">${meta.label}</span>
          <span style="color:#64748b; font-size:11px;">${time}</span>
        </div>
        <div style="font-size:13px; color:#f8fafc;">${a.message}</div>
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

function escapeHtml(str) {
  return String(str).replace(/'/g, "\\'").replace(/"/g, '&quot;');
}

initDashboard();