
# 🎫 TicketKaton

**A high-concurrency multimodal ticket booking platform for Buses, Trains, and River Launches in Bangladesh.**  
Search routes, pick seats on an interactive live seat map, complete simulated payments, and generate printable boarding-pass tickets—engineered to prevent double-booking under heavy traffic.

[![Go](https://img.shields.io/badge/Backend-Go-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![React](https://img.shields.io/badge/Frontend-React_19-61DAFB?style=flat-square&logo=react&logoColor=black)](https://react.dev/)
[![PostgreSQL](https://img.shields.io/badge/Database-Supabase_PostgreSQL-336791?style=flat-square&logo=postgresql&logoColor=white)](https://supabase.com/)
[![Redis](https://img.shields.io/badge/Cache_&_Locks-Upstash_Redis-DC382D?style=flat-square&logo=redis&logoColor=white)](https://upstash.com/)

> ⚠️ **Academic & Portfolio Demo:** Operators, schedules, seat layouts, and fares are fictional. Payment gateways are simulated and no real transactions occur.

---

## 📋 Table of Contents

1. [The Problem & Solution](#the-problem--solution)
2. [Key Features](#key-features)
3. [Tech Stack & Infrastructure](#tech-stack--infrastructure)
4. [System Architecture](#system-architecture)
5. [Atomic Seat Locking (Redis Lua)](#atomic-seat-locking-redis-lua)
6. [End-to-End Booking Flow](#end-to-end-booking-flow)
7. [Project Structure](#project-structure)
8. [Getting Started (Local Setup)](#getting-started-local-setup)
9. [Environment Variables](#environment-variables)
10. [Demo Credentials](#demo-credentials)
11. [API Reference](#api-reference)
12. [Database Schema](#database-schema)
13. [Business Rules & Cancellation Policy](#business-rules--cancellation-policy)
14. [Security Highlights](#security-highlights)
15. [Running Tests](#running-tests)
16. [Limitations & Roadmap](#limitations--roadmap)
17. [Team](#team)

---

## 💡 The Problem & Solution

During peak travel seasons like Eid or flash sales, thousands of users attempt to book the exact same seat simultaneously. Without strict concurrency control, systems suffer from the **double-booking race condition**, where two users pay for seat `A3` within the same millisecond.

**TicketKaton** solves this using a two-layer state architecture:

| Layer | Technology | Responsibility |
| :--- | :--- | :--- |
| **Ephemeral Lock Layer** | **Upstash Redis** (Atomic Lua Scripts + TTL) | Holds selected seats temporarily during checkout with zero race conditions and automatic expiration. |
| **Durable Storage Layer** | **Supabase PostgreSQL** (ACID Transactions) | Stores permanent bookings, PNR tickets, payment records, user profiles, and audit logs. |

---

## ✨ Key Features

### 🧳 For Passengers
- **Smart Trip Search:** Search across **Bus**, **Train**, and **Launch** modes by origin, destination, and travel date with city auto-suggestions.
- **Dynamic Live Seat Maps:** Renders vehicle-specific layouts dynamically (2×2 buses, train coaches with Shovon/AC/Cabin classes, and launch decks/cabins).
- **Multi-Seat Selection:** Hold and book **up to 4 seats** in a single transaction with individual passenger details per seat.
- **5-Minute Checkout Timer:** Real-time countdown synchronized with Redis TTL seat holds.
- **Simulated Payment Gateway:** Test payment flows via **bKash, Nagad, SSLCommerz, or Mock** with `success`, `fail`, and `cancel` outcomes.
- **Email OTP Verification:** Account registration secured with a 6-digit OTP sent via Gmail SMTP.
- **Trip Management & Cancellation:** View upcoming/past trips, print boarding-pass style tickets, preview time-based refunds, and cancel bookings.

### 🛠️ For Operators & Admins (RBAC)
- **Counter Ticketing:** Issue walk-in counter tickets directly from the admin portal.
- **Inventory Management:** Create and manage routes, vehicles (with custom JSONB seat configurations), and scheduled trips.
- **Super Admin Controls:** Onboard new transport operators and assign `OPERATOR_ADMIN` accounts.

---

## 🧰 Tech Stack & Infrastructure

- **Backend:** Go (`chi` router, Clean Architecture: `handler → service → repository`)
- **Database:** PostgreSQL hosted on **Supabase** (connected via `pgx/v5` pooler)
- **In-Memory Store & Distributed Locks:** Redis hosted on **Upstash** (TLS `rediss://` via `go-redis`)
- **Authentication & Email:** Custom JWT (HMAC-SHA256), `bcrypt` password hashing, Gmail SMTP for OTP delivery
- **Frontend:** React 19, Vite, React Router, Axios, `lucide-react`, Custom Responsive CSS

---

## 🏗️ System Architecture

```mermaid
flowchart TD
    A[React 19 + Vite Frontend] -->|HTTP JSON :8080| B[Go chi Router]
    B --> M[Middleware: RequestID, RealIP, Logger, Recoverer, Timeout, CORS]
    M --> J[JWT Auth & Role Guard]
    J --> S[Service Layer]
    S -->|Atomic Lua Seat Locks & TTL| R[(Upstash Redis)]
    S -->|ACID Transactions| P[(Supabase PostgreSQL)]
    S -->|6-Digit OTP Emails| E[Gmail SMTP]
```

---

## 🔒 Atomic Seat Locking (Redis Lua)

When a passenger selects seats, the Go backend executes a **single atomic Lua script** inside Redis:

1. Checks if **any** of the requested seat keys are currently locked.
2. If **at least one** seat is already held, the script aborts immediately and locks **nothing** (preventing partial locks).
3. If **all** seats are free, Redis locks every requested seat under the user's ID with a **5-minute TTL**.

If the user closes their browser or fails to pay in time, Redis automatically expires the locks—requiring zero cron jobs for abandoned carts. A separate Lua script verifies lock ownership before allowing manual early release.

---

## 🔄 End-to-End Booking Flow

```mermaid
sequenceDiagram
    participant U as Passenger (React)
    participant API as Go API Server
    participant R as Upstash Redis
    participant DB as Supabase PostgreSQL

    U->>API: POST /seats/hold (seat IDs)
    API->>R: Execute Atomic Lua Lock (5m TTL)
    R-->>API: Locked or Conflict
    U->>API: POST /payments/initiate (passenger info)
    API->>DB: Create PENDING payment (server-calculated fare)
    U->>API: POST /payments/{id}/simulate (success)
    API->>R: Verify user still owns seat locks
    API->>DB: SQL TX: Mark seats BOOKED, generate PNR tickets & SUCCESS payment
    API->>R: Release temporary Redis locks
    API-->>U: Confirmed Booking + PNR
```

---

## 📂 Project Structure

```text
Ticket-Katon/
├── backend/
│   ├── cmd/api/main.go            # Entry point, route wiring, graceful shutdown
│   ├── internal/
│   │   ├── config/                # Environment configuration loader
│   │   ├── database/              # Supabase pgx pool & Upstash Redis clients
│   │   ├── domain/                # Entities, DTOs, custom domain errors
│   │   ├── handler/http/          # REST controllers (auth, trips, seats, bookings, payments, admin)
│   │   ├── middleware/            # JWT verification & RBAC role guards
│   │   ├── pkg/mailer/            # Gmail SMTP & dev-mode console mailers
│   │   ├── pkg/token/             # JWT generation & validation
│   │   ├── repository/postgres/   # SQL queries & transaction helpers
│   │   └── service/               # Business logic & Redis Lua scripts
│   ├── migrations/                # SQL schema migrations
│   ├── scripts/seed.sql           # Demo operators, routes, trips & accounts
│   └── .env.example
├── frontend/
│   └── src/
│       ├── pages/                 # Home, SearchResults, SeatSelect, Profile, Login, Register, VerifyEmail, AdminDashboard
│       ├── components/            # Navbar, Footer, CityInput, PageLoader, TeamSection
│       ├── context/AuthContext.jsx
│       ├── services/api.js        # Axios client with JWT interceptors
│       └── data/team.js
├── project_overview.txt           # Architecture & system design notes
└── goal.txt                       # Development roadmap
```

---

## 🚀 Getting Started (Local Setup)

### Prerequisites
- **Go** (check `backend/go.mod` for exact version)
- **Node.js** 20+ and `npm`
- **PostgreSQL** database (e.g., [Supabase](https://supabase.com))
- **Redis** instance (e.g., [Upstash](https://upstash.com) with `rediss://` TLS URL)
- *(Optional)* Gmail account with an **App Password** for real OTP emails

### 1. Clone the Repository
```bash
git clone https://github.com/siam1082/Ticket-Katon.git
cd Ticket-Katon
```

### 2. Initialize the Database
Run the migrations and seed script in order using `psql` or the **Supabase SQL Editor**:
```bash
psql "$DATABASE_URL" -f backend/migrations/000001_init.sql
psql "$DATABASE_URL" -f backend/migrations/000002_email_verification.sql
psql "$DATABASE_URL" -f backend/scripts/seed.sql
```
> **Tip:** `seed.sql` generates trips for today and the next 7 days. Re-run it anytime to refresh demo schedules.

### 3. Configure & Run the Backend
```bash
cd backend
cp .env.example .env
# Fill in DATABASE_URL, REDIS_URL, JWT_SECRET, and optional SMTP credentials
go mod tidy
go run ./cmd/api
```
The API server will start on `http://localhost:8080`. Verify via `http://localhost:8080/health`.

### 4. Configure & Run the Frontend
Open a second terminal:
```bash
cd frontend
npm install
npm run dev
```
Open `http://localhost:5173` in your browser.

---

## ⚙️ Environment Variables

Configure these inside `backend/.env` (never commit `.env` to Git):

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `PORT` | No | `8080` | HTTP server port |
| `ENV` | No | `development` | `development` displays OTP on-screen if SMTP is disabled; use `production` when deployed |
| `DATABASE_URL` | **Yes** | — | Supabase / PostgreSQL connection string |
| `REDIS_URL` | **Yes** | — | Upstash / Redis TLS URL (`rediss://default:pass@host:6379`) |
| `JWT_SECRET` | **Yes** | dev default | Strong secret key for signing JWTs |
| `SMTP_HOST` | Optional | empty | Set to `smtp.gmail.com` for real email OTPs; leave empty for dev/demo mode |
| `SMTP_PORT` | No | `587` | `587` (STARTTLS) or `465` (SSL) |
| `SMTP_USERNAME` | Optional | — | Your Gmail address |
| `SMTP_PASSWORD` | Optional | — | 16-character Google **App Password** |
| `SMTP_FROM` | No | `SMTP_USERNAME` | Sender display name (e.g., `TicketKaton <you@gmail.com>`) |

---

## 🔑 Demo Credentials

Populated automatically by `backend/scripts/seed.sql` (includes routes for **Dhaka ⇄ Sylhet**, **Dhaka ⇄ Barishal**, and **Dhaka ⇄ Chattogram**):

| Role | Email | Password |
| :--- | :--- | :--- |
| **Super Admin** | `admin@ticketkaton.demo` | `Admin@12345` |
| **Operator Admin** | `operator@ticketkaton.demo` | `Oper@12345` |
| **Passenger** | `passenger@ticketkaton.demo` | `Demo@12345` |

---

## 📡 API Reference

Base URL: `/api/v1` · 🔒 indicates `Authorization: Bearer <token>` is required.

### Public Endpoints
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/health` *(root)* | Server health check |
| `GET` | `/cities` | City auto-suggestions (`?q=&limit=`) |
| `POST` | `/auth/register` | Register passenger & dispatch 6-digit OTP |
| `POST` | `/auth/verify-email` | Verify email with OTP code |
| `POST` | `/auth/resend-code` | Resend verification OTP |
| `POST` | `/auth/login` | Authenticate and receive JWT |
| `GET` | `/trips/search` | Search trips (`?origin=&destination=&date=&type=BUS\|TRAIN\|LAUNCH`) |
| `GET` | `/trips/{tripID}/seats` | Fetch live seat map, status, and class pricing |

### Passenger Endpoints 🔒
| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/auth/profile` | Get logged-in user details |
| `POST` | `/seats/hold` | Atomically lock up to 4 seats for 5 minutes |
| `POST` | `/seats/release` | Manually release held seats |
| `POST` | `/payments/initiate` | Initiate payment with passenger details |
| `GET` | `/payments/{paymentID}` | Check payment status |
| `POST` | `/payments/{paymentID}/simulate` | Simulate `success`, `fail`, or `cancel` |
| `GET` | `/bookings/my` | List user's booking history |
| `GET` | `/bookings/{pnr}` | Fetch booking & ticket details by PNR |
| `GET` | `/bookings/{pnr}/cancellation` | Preview refund eligibility & amount |
| `POST` | `/bookings/{pnr}/cancel` | Cancel booking and trigger refund state |

### Admin & Operator Endpoints 🔒
| Method | Endpoint | Access | Description |
| :--- | :--- | :--- | :--- |
| `POST` | `/admin/tickets/issue` | Operator / Super | Issue counter tickets directly |
| `GET, POST` | `/admin/trips` | Operator / Super | List or schedule new trips |
| `GET, POST` | `/admin/routes` | Operator / Super | List or create routes |
| `GET, POST` | `/admin/vehicles` | Operator / Super | List or register vehicles |
| `GET, POST` | `/admin/operators` | Super Admin (`POST`) | Manage transport operators |
| `GET, POST, DELETE` | `/admin/operator-admins` | Super Admin | Manage operator admin accounts |

---

## 🗄️ Database Schema

```text
operators ──< vehicles (seat_layout_config JSONB)
operators ──< users (OPERATOR_ADMIN)
routes ──< trips >── vehicles
trips ──< trip_seat_inventory   (AVAILABLE | HELD | BOOKED)
users ──< bookings >── trips
bookings ──< tickets            (one per passenger & seat)
bookings ──< payments           (INITIATED | SUCCESS | FAILED | REFUNDED)
users ──< email_verifications   (bcrypt-hashed OTP codes)
```

Vehicle seat layouts are stored as flexible `JSONB` documents, allowing new bus, train coach, or launch cabin configurations without database schema migrations.

---

## 📜 Business Rules & Cancellation Policy

| Parameter | Rule |
| :--- | :--- |
| **Seat Hold Duration** | 5 minutes |
| **Max Seats per Booking** | 4 seats |
| **OTP Expiration** | 10 minutes (60s resend cooldown) |
| **Brute-Force Lockout** | Temporary block after 5 failed login attempts |

**Refund Tiers (Demo Policy):**
- **≥ 24 hours before departure:** 90% refund
- **6 to 24 hours before departure:** 50% refund
- **2 to 6 hours before departure:** Cancellation allowed (0% refund)
- **< 2 hours before departure:** Cancellation closed

*A background worker runs every 60 seconds to clean up stale pending payments.*

---

## 🛡️ Security Highlights

- **Server-Side Fare Calculation:** Ticket prices are always computed on the backend from database records—client payloads cannot manipulate prices.
- **Credential & OTP Hashing:** Both passwords and 6-digit OTP codes are hashed using `bcrypt` before storage.
- **RBAC Middleware:** Strict role enforcement separating `CUSTOMER`, `OPERATOR_ADMIN`, and `SUPER_ADMIN` routes.
- **Hardened HTTP Layer:** Request body size limits, context timeouts, email header-injection protection, and rate limiting on authentication endpoints.

---

## 🧪 Running Tests

```bash
cd backend
go test ./...
```
Includes unit tests covering cancellation refund tiers, authentication validation, admin workflows, city search, and email delivery.

---

## 🚧 Limitations & Roadmap

- **Current Limitations:** Simulated payment gateways; in-memory rate limiter (single-instance); localhost API base URL configured in `frontend/src/services/api.js`.
- **Upcoming Roadmap:**
  - [ ] Docker & Docker Compose setup for one-command deployment
  - [ ] Cloud deployment (Render / Railway + Vercel)
  - [ ] Server-side downloadable PDF boarding passes
  - [ ] Distributed Redis-backed rate limiting
  - [ ] Sandbox integration with SSLCommerz

---

## 👨‍💻 Team

Developed by Computer Science & Engineering students at **Shahjalal University of Science and Technology (SUST), Sylhet**.

| Developer | Key Contributions | GitHub |
| :--- | :--- | :--- |
| **Toufiqul Hossain Siam** | Redis Lua atomic seat-locking engine, database schema & Supabase/Upstash setup, initial React frontend | [@siam1082](https://github.com/siam1082) |
| **Mohammad Hasibur Rahman** | Booking & payment transaction flow, cancellation/refund logic, admin & operator portal | [@Hasib-2005](https://github.com/Hasib-2005) |

---

*Built as an academic full-stack systems engineering project. All transport operators, schedules, and fares are fictional.*
