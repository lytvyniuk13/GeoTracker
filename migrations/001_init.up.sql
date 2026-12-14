CREATE EXTENSION IF NOT EXISTS postgis;

-- 1. Користувачі системи
CREATE TABLE users (
    id            SERIAL PRIMARY KEY,
    email         VARCHAR(255) UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    full_name     VARCHAR(100) NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Об'єкти відстеження
CREATE TABLE devices (
    id              SERIAL PRIMARY KEY,
    user_id         INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            VARCHAR(100) NOT NULL,
    device_type     VARCHAR(30) NOT NULL DEFAULT 'phone',
    is_this_device  BOOLEAN NOT NULL DEFAULT FALSE,
    client_uid      VARCHAR(64),
    api_token       VARCHAR(64) UNIQUE NOT NULL,
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    last_seen_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE device_connections (
    id          SERIAL PRIMARY KEY,
    watcher_id  INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id   INT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    custom_name VARCHAR(100),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (watcher_id, device_id)
);

-- Лише один запис "Цей пристрій" на кожен унікальний фізичний девайс (client_uid) у межах акаунта
CREATE UNIQUE INDEX idx_devices_unique_client_per_user
    ON devices (user_id, client_uid)
    WHERE is_this_device = TRUE AND client_uid IS NOT NULL;

-- 3. Збережені маршрути (існують весь час, поки існує пристрій)
CREATE TABLE routes (
    id              SERIAL PRIMARY KEY,
    device_id       INT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    name            VARCHAR(150) NOT NULL,
    status          VARCHAR(20) NOT NULL DEFAULT 'recording', -- 'recording', 'completed'
    started_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at        TIMESTAMPTZ,
    distance_meters DOUBLE PRECISION NOT NULL DEFAULT 0,
    avg_speed       REAL NOT NULL DEFAULT 0 -- у м/с
);

-- 4. Історія геокоординат
CREATE TABLE locations (
    id            BIGSERIAL PRIMARY KEY,
    device_id     INT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    route_id      INT NULL REFERENCES routes(id) ON DELETE CASCADE,
    geom          GEOGRAPHY(Point, 4326) NOT NULL,
    speed         REAL DEFAULT 0,
    accuracy      REAL,
    battery_level SMALLINT CHECK (battery_level BETWEEN 0 AND 100),
    recorded_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 5. Геозони з підтримкою кольору
CREATE TABLE geofences (
    id            SERIAL PRIMARY KEY,
    user_id       INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          VARCHAR(100) NOT NULL,
    color         VARCHAR(20) NOT NULL DEFAULT '#10b981',
    area          GEOGRAPHY(Polygon, 4326) NOT NULL,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 6. Сповіщення (4 типи: ENTER, EXIT, ROUTE_STARTED, ROUTE_FINISHED)
CREATE TABLE alerts (
    id            BIGSERIAL PRIMARY KEY,
    user_id       INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id     INT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    geofence_id   INT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    route_id      INT NULL REFERENCES routes(id) ON DELETE CASCADE,
    event_type    VARCHAR(30) NOT NULL,
    message       TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_locations_geom ON locations USING GIST (geom);
CREATE INDEX idx_locations_device_time ON locations (device_id, recorded_at DESC);
CREATE INDEX idx_locations_route_time ON locations (route_id, recorded_at ASC);
CREATE INDEX idx_geofences_area ON geofences USING GIST (area);
CREATE INDEX idx_devices_user_id ON devices (user_id);
CREATE INDEX idx_routes_device_id ON routes (device_id, started_at DESC);
CREATE INDEX idx_alerts_user_id ON alerts (user_id, created_at DESC);