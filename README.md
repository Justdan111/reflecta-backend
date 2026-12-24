# Reflecta Backend

Reflecta is a personal reflection and mood-tracking API. Users register an account, log short daily reflections with a mood score, and get back weekly summaries and insights about their emotional patterns (average mood, top emotion, journaling streak, and generated insight text).

Built with **Go**, **Fiber**, and **MongoDB**.

## Tech Stack

| Component | Technology |
|-----------|------------|
| Language | Go 1.27 |
| Web framework | [Fiber v2](https://gofiber.io/) |
| Database | MongoDB (official Go driver) |
| Auth | JWT (`golang-jwt/jwt/v5`) + bcrypt password hashing |
| Config | `.env` file loaded via `godotenv` |
| Deployment | Docker + Docker Compose |

## Features

- **User accounts** — register and log in with email/password; passwords are bcrypt-hashed and a JWT is returned on success.
- **Reflections** — authenticated users create journal entries with a mood score (1–5) and a note (max 500 characters).
- **Weekly summary** — per-day average mood for the current week (Mon–Sun), average mood label, most frequent emotion, post count, daily journaling streak, and a generated insight message.
- **AI weekly reflection (opt-in)** — a few warm sentences on the week's entries, written by Claude. Off for everyone until they turn it on, and offered only when `ANTHROPIC_API_KEY` is set.
- **Personal insights** — mood distribution by day of week (as 0–100 chart values with colors), a "mood uplift" insight card, and a reflective prompt question.
- **Rate limiting** — global limit of 100 requests per minute per client.
- **Request logging** — Fiber's logger middleware on all routes.

## Project Structure

```
├── cmd/
│   └── server/
│       └── main.go              # Entry point: env, DB, middleware, routes
├── internal/
│   ├── config/                  # Environment variable loading
│   ├── controllers/             # Auth and reflection handlers
│   ├── database/                # MongoDB connection
│   ├── middleware/              # JWT auth middleware
│   ├── models/                  # User and Reflection models
│   ├── routes/                  # Route definitions
│   └── utils/                   # JWT helpers, validation, mutex lock
├── docker-compose.yml           # API + MongoDB services
├── Dockerfile
└── go.mod
```

## Getting Started

### Prerequisites

- Go 1.26+ (go.mod pins the go1.27.5 toolchain; `go` downloads it automatically)
- MongoDB (local instance, or use Docker Compose below)

### Configuration

Copy `.env.example` to `.env` and fill in your values:

```env
PORT=4000
JWT_SECRET=            # at least 32 characters: openssl rand -hex 32
MONGO_URI=mongodb://localhost:27017
MONGO_ROOT_USERNAME=reflecta
MONGO_ROOT_PASSWORD=   # letters and numbers only: openssl rand -hex 24
ANTHROPIC_API_KEY=     # optional: turns on AI weekly reflections
```

The server refuses to start if `JWT_SECRET` is missing or shorter than 32 characters.

### Run locally

```bash
go mod download
go run cmd/server/main.go
```

The server starts on `http://localhost:4000`.

### Run with Docker

```bash
docker-compose up --build
```

This starts the API on port `4000` and a MongoDB 7 container with a persistent volume. MongoDB requires the `MONGO_ROOT_USERNAME` / `MONGO_ROOT_PASSWORD` from `.env` and is only reachable from this machine (`127.0.0.1:27017`). The root user is created only when the volume is empty, so if you already have a volume from an older setup, recreate it with `docker compose down -v` (this deletes its data).

Health check: `GET /health` returns `{"status":"ok"}` when the API can reach MongoDB.

### Timezones

Send the user's IANA timezone in an `X-Timezone` header (e.g. `Africa/Lagos`) so weeks, weekdays and streaks follow their local midnight. Without it, the server uses UTC.

### Tests

```bash
go test ./...
```

Database tests use a throwaway database on `TEST_MONGO_URI` (default `mongodb://localhost:27017`) and are skipped if it isn't reachable. With the Compose setup, use `TEST_MONGO_URI="mongodb://USER:PASS@localhost:27017/?authSource=admin"`.

## API Reference

Base URL: `http://localhost:4000/api`

| Method | Endpoint | Auth | Description |
|--------|----------|------|-------------|
| POST | `/api/auth/register` | No | Create an account, returns JWT + user |
| POST | `/api/auth/login` | No | Log in, returns JWT + user |
| GET | `/api/auth/profile` | Yes | Get the current user's profile |
| POST | `/api/auth/logout` | Yes | Revoke the current token |
| GET | `/api/user/me` | Yes | Get the current user's ID from the token |
| DELETE | `/api/user/me` | Yes | Delete the account and all its reflections (body: `{"password"}`) |
| GET | `/api/user/me/ai` | Yes | `{enabled, available}`: whether the user opted in to AI, and whether the server offers it |
| PUT | `/api/user/me/ai` | Yes | Opt in or out (body: `{"enabled": true\|false}`); opting out deletes saved AI reflections |
| POST | `/api/reflections` | Yes | Create a reflection entry |
| GET | `/api/reflections` | Yes | List reflections, newest first (`?limit=` 1–100, `?cursor=`) |
| PUT | `/api/reflections/:id` | Yes | Edit a reflection's mood and note |
| DELETE | `/api/reflections/:id` | Yes | Delete one reflection |
| DELETE | `/api/reflections` | Yes | Delete all of the user's reflections |
| GET | `/api/reflections/export` | Yes | Download everything stored for the user as JSON |
| GET | `/api/reflections/weekly` | Yes | Weekly mood summary |
| GET | `/api/reflections/weekly/reflection` | Yes | AI reflection on this week's entries (opted-in users only) |
| GET | `/api/reflections/insights` | Yes | Mood distribution and insights |

Protected endpoints require the header:

```
Authorization: Bearer <token>
```

Errors are returned as `{"message": "..."}` with an appropriate HTTP status code.

### Register / Login

```json
POST /api/auth/register
{ "name": "Jane Doe", "email": "jane@example.com", "password": "secret123" }

POST /api/auth/login
{ "email": "jane@example.com", "password": "secret123" }
```

Both respond with:

```json
{
  "token": "<jwt>",
  "user": { "id": "...", "name": "Jane Doe", "email": "jane@example.com" }
}
```

### Create Reflection

```json
POST /api/reflections
{ "mood": 4, "note": "Had a productive day." }
```

- `mood` — integer 1–5 (1 Sad, 2 Pensive, 3 Neutral, 4 Calm, 5 Radiant)
- `note` — string, max 500 characters

### History

`GET /api/reflections?limit=20` returns a page of reflections, newest first:

```json
{ "items": [{ "id": "...", "mood": 4, "note": "...", "createdAt": "2026-12-21T09:30:00Z" }], "nextCursor": "..." }
```

Pass `nextCursor` back as `?cursor=` for the next page. It is empty on the last page. Editing, deleting or exporting only ever touches the caller's own reflections, and another user's ID returns 404.

### Delete account

`DELETE /api/user/me` with `{"password": "..."}` permanently deletes the user and all of their reflections, then revokes the token that made the request. A missing or wrong password returns 403.

### Weekly Summary

`GET /api/reflections/weekly` returns per-day averages for the current Monday–Sunday week:

```json
{
  "weeklyData": [{ "day": "MON", "mood": 3.5 }, ...],
  "dateRange": "Jul 14 — Jul 20",
  "avgMood": "Positive",
  "topEmotion": "Calm",
  "reflections": "5 Posts",
  "streak": "3 Days",
  "insight": "You had a great week! ..."
}
```

### AI weekly reflection

Opt-in, per person. `GET /api/reflections/weekly/reflection` sends this week's entries (day, mood and note; never the name, email or any ID) to Claude (`claude-opus-5-5`) and returns:

```json
{ "summary": "You seemed lightest on the days you got outside…", "generatedAt": "2026-12-22T09:30:00Z", "entryCount": 4 }
```

- `summary` is `null` when there are no entries this week; nothing is sent then.
- The reflection is saved and reused until that week's entries are added to, edited or deleted, so opening the Weekly screen again costs nothing.
- At most 6 new reflections per person in 24 hours (429 after that). The limit counts attempts in `ai_usage`, which holds only a timestamp and expires after a day.
- 403 until the user opts in, 503 when `ANTHROPIC_API_KEY` isn't set, 502 if the API call fails, 422 if the model declines (the request opts into server-side refusal fallbacks first).
- Opting out, Clear All Reflections and Delete Account all delete saved reflections.

### Insights

`GET /api/reflections/insights` returns chart-ready data for the current week:

```json
{
  "moodDistribution": [{ "day": "Mon", "value": 70, "color": "#6D5D8B" }, ...],
  "moodUplift": {
    "value": "+24%",
    "title": "Positive trend detected",
    "description": "..."
  },
  "aiInsight": "What patterns do you see in your reflections?"
}
```

`value` is the day's average mood converted to a 0–100 scale; low-mood days (≤ 2.5 average) are colored amber (`#C9A24D`) instead of the default purple.

## Data Models

**User** (`users` collection)

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | |
| `name` | string | |
| `email` | string | Must be unique (checked at registration) |
| `password` | string | bcrypt hash, never returned in JSON |
| `created_at` | int64 | Unix timestamp |

**Reflection** (`reflections` collection)

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | |
| `user_id` | ObjectID | Owner of the entry |
| `mood` | int | 1–5 |
| `note` | string | Max 500 characters |
| `date` | datetime | Set at creation |
| `created_at` | datetime | Used for weekly grouping and streaks |
