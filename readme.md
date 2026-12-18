# Grab My Seat — Full-Stack Movie Ticket Reservation System

**Grab My Seat** is a full-stack movie ticket reservation system built with a **Go (Gin)** REST & Server-Sent Events (SSE) backend, **PostgreSQL 18.7** (`pgxpool`) for ACID-compliant transactional persistence, **golang-migrate** for versioned schema & seed data migrations, **Redis** for atomic seat locking and Pub/Sub real-time broadcasting, and a **React 19 (Vite)** single-page frontend.

## Table of Contents

1. [Complete Technology Stack](#1-complete-technology-stack)
2. [System Architecture & Diagrams (ER, Class, UML)](#2-system-architecture--diagrams-er-class-uml)
3. [PostgreSQL Database Schema, Indexes & Migrations](#3-postgresql-database-schema-indexes--migrations)
4. [End-to-End System Flows](#4-end-to-end-system-flows)
5. [Complete Feature Inventory](#5-complete-feature-inventory)
6. [Codebase Architecture & File-by-File Reference](#6-codebase-architecture--file-by-file-reference)
7. [Complete REST & SSE API Reference](#7-complete-rest--sse-api-reference)
8. [Environment Configuration, Migrations & Local Setup](#8-environment-configuration-migrations--local-setup)

---

## 1. Complete Technology Stack

### Backend (`movie-booking-backend`)

- **Language & Web Framework:** Go `1.27.3` with **Gin** (`github.com/gin-gonic/gin v1.12.0`) and **Gin CORS** (`github.com/gin-contrib/cors v1.7.11`)
- **Primary Database:** **PostgreSQL 18.7** accessed via **pgx/v5** connection pooling (`github.com/jackc/pgx/v5/pgxpool v5.13.0`)
- **Database Migrations:** **golang-migrate** (`github.com/golang-migrate/migrate/v4`) with PostgreSQL and `file://` source drivers for automated, versioned schema and seed data execution on server startup
- **In-Memory Store & Real-Time Broker:** **Redis** via **go-redis/v9** (`github.com/redis/go-redis/v9 v9.24.0`) used for:
  - Atomic 10-minute seat locking (`SET NX EX`)
  - Temporary pending checkout session caching (`pending_booking:<id>`)
  - Live seat state overlay (`MGET`)
  - Real-time event broadcasting (`PUBLISH` / `SUBSCRIBE` on `showtime:<id>`)
- **Authentication & Security:**
  - **JWT** (`github.com/golang-jwt/jwt/v5 v5.3.1`, HS256 signed tokens with 7-day expiry)
  - **Password Hashing:** `golang.org/x/crypto/bcrypt`
  - **Google OAuth 2.0 Verification:** `google.golang.org/api/idtoken` for server-side validation of Google Identity Services tokens
- **Configuration:** `github.com/joho/godotenv v1.5.1` (with PayU payment configuration keys `TEST_KEY`, `PAYU_SALT`, `PAYU_BASE_URL` supported in `config.go`)

### Frontend (`movie-booking-frontend`)

- **Core Framework & Bundler:** **React `19.3.1`** (`react-dom 19.3.1`) powered by **Vite `8.3.6`** (`@vitejs/plugin-react` / Rolldown) and linted with **Oxlint `1.90.0`**
- **Routing:** **React Router DOM `7.18.6`** (client-side SPA routing with `ProtectedRoute`, `AdminRoute`, and Vercel SPA rewrite rules in `vercel.json`)
- **HTTP & Real-Time Streaming:**
  - **Axios `1.21.1`** with request/response interceptors for automatic `Bearer <token>` injection and `401` token cleanup
  - **Native `EventSource` API** for subscribing to backend SSE seat updates (`/showtimes/:id/stream`)
- **Icons & Identity:** **Lucide React `1.79.0`** and **Google Identity Services (`accounts.google.com/gsi/client`)**
- **Styling:** Custom CSS architecture in `src/index.css` using CSS variables, responsive grids, modals, perforated cinema ticket layout, and floating-label admin forms

---

## 2. System Architecture & Diagrams (ER, Class, UML)

> **Note:** All diagrams below use **Mermaid** syntax, which renders automatically on GitHub, GitLab, Notion, VS Code, or at [mermaid.live](https://mermaid.live).

### 2.1 Entity-Relationship (ER) Diagram (Exact PostgreSQL 18.7 Schema)

```mermaid
erDiagram
    USERS ||--o{ BOOKINGS : "places"
    USERS ||--o{ MOVIE_REVIEWS : "writes"
    USERS ||--o{ MOVIE_RATINGS : "rates"
    USERS ||--o{ SHOWTIME_SEATS : "locked_by"
    MOVIES ||--o{ MOVIE_REVIEWS : "receives"
    MOVIES ||--o{ MOVIE_RATINGS : "receives"
    MOVIES ||--o{ SHOWTIMES : "screened_in"
    CITIES ||--o{ THEATERS : "contains"
    THEATERS ||--o{ SCREENS : "houses"
    SCREENS ||--o{ SEATS : "has_layout"
    SCREENS ||--o{ SHOWTIMES : "hosts"
    SHOWTIMES ||--o{ SHOWTIME_SEATS : "generates"
    SHOWTIMES ||--o{ BOOKINGS : "booked_for"
    SEATS ||--o{ SHOWTIME_SEATS : "instantiated_as"
    BOOKINGS ||--o{ SHOWTIME_SEATS : "reserves"

    USERS {
        uuid id PK
        varchar full_name
        varchar email UK
        text password_hash
        varchar google_id UK
        text avatar_url
        varchar auth_provider
        varchar role
        timestamptz created_at
        timestamptz updated_at
    }

    CITIES {
        int id PK
        varchar name UK
        varchar state
        text icon_url
        boolean is_popular
    }

    THEATERS {
        uuid id PK
        int city_id FK
        varchar name
        text address
        text logo_url
        timestamptz created_at
        varchar status
    }

    SCREENS {
        uuid id PK
        uuid theater_id FK
        varchar name
        int total_seats
    }

    SEATS {
        uuid id PK
        uuid screen_id FK
        varchar row_label
        int seat_number
        varchar seat_type
    }

    MOVIES {
        uuid id PK
        varchar title
        text description
        varchar certificate
        text poster_url
        numeric rating
        int duration_mins
        text[] genres
        text[] languages
        text[] formats
        varchar section_tag
        date release_date
        timestamptz created_at
        int user_ratings
        boolean is_featured
    }

    MOVIE_RATINGS {
        uuid id PK
        uuid user_id FK
        uuid movie_id FK
        numeric rating
        timestamptz created_at
        timestamptz updated_at
    }

    MOVIE_REVIEWS {
        uuid id PK
        uuid user_id FK
        uuid movie_id FK
        int rating
        text review_text
        timestamptz created_at
        timestamptz updated_at
    }

    SHOWTIMES {
        uuid id PK
        uuid movie_id FK
        uuid screen_id FK
        timestamptz start_time
        timestamptz end_time
        varchar language
        varchar format
        numeric price
        jsonb tier_prices
        varchar status
    }

    SHOWTIME_SEATS {
        uuid id PK
        uuid showtime_id FK
        uuid seat_id FK
        uuid booking_id FK
        varchar status
        uuid locked_by FK
        timestamptz locked_until
    }

    BOOKINGS {
        uuid id PK
        uuid user_id FK
        uuid showtime_id FK
        numeric total_amount
        varchar status
        varchar payment_method
        varchar payment_ref
        timestamptz created_at
    }

    SCHEMA_MIGRATIONS {
        bigint version PK
        boolean dirty
    }
```

### 2.2 Class Diagram (Backend Domain Models, Controllers & Data Layer)

```mermaid
classDiagram
    class Config {
        +string Port
        +string DatabaseURL
        +string JWTSecret
        +string PayUKey
        +string PayUSalt
        +string PayUBaseURL
        +string FrontendURL
        +string GoogleClient
        +string RedisAddr
        +LoadConfig() Config
    }

    class MigrationRunner {
        +runMigrations(databaseURL string)
    }

    class User {
        +string ID
        +string FullName
        +string Email
        +string PasswordHash
        +string GoogleID
        +string AvatarURL
        +string AuthProvider
        +string Role
        +time.Time CreatedAt
        +time.Time UpdatedAt
    }

    class Movie {
        +string ID
        +string Title
        +string Description
        +string Certificate
        +string PosterURL
        +float64 Rating
        +int DurationMins
        +[]string Genres
        +[]string Languages
        +[]string Formats
        +string SectionTag
        +string ReleaseDate
        +time.Time CreatedAt
        +int UserRatings
        +bool IsFeatured
    }

    class MovieReview {
        +string ID
        +string UserID
        +string MovieID
        +string UserName
        +string AvatarURL
        +int Rating
        +string ReviewText
        +time.Time CreatedAt
        +time.Time UpdatedAt
    }

    class City {
        +int ID
        +string Name
        +string State
        +string IconURL
        +bool IsPopular
    }

    class Theater {
        +string ID
        +int CityID
        +string CityName
        +string Name
        +string Address
        +string LogoURL
        +string Status
        +time.Time CreatedAt
    }

    class Screen {
        +string ID
        +string TheaterID
        +string Name
        +int TotalSeats
    }

    class Seat {
        +string ID
        +string ScreenID
        +string RowLabel
        +int SeatNumber
        +string SeatType
    }

    class ShowTime {
        +string ID
        +string MovieID
        +string ScreenID
        +time.Time StartTime
        +time.Time EndTime
        +string Language
        +string Format
        +float64 Price
        +map TierPrices
        +string Status
    }

    class ShowtimeSeatView {
        +string ShowtimeSeatID
        +string SeatID
        +string RowLabel
        +int SeatNumber
        +string SeatType
        +string Status
        +float64 Price
    }

    class Booking {
        +string ID
        +string UserID
        +string ShowtimeID
        +float64 TotalAmount
        +string Status
        +string PaymentMethod
        +string PaymentRef
        +time.Time CreatedAt
    }

    class AuthController {
        -pgxpool.Pool DB
        -string JWTSecret
        -string GoogleClient
        +Register(c *gin.Context)
        +Login(c *gin.Context)
        +GoogleLogin(c *gin.Context)
        +GetMe(c *gin.Context)
        +UpdateMe(c *gin.Context)
        -generateJWT(userID, role string) string
    }

    class MovieController {
        -pgxpool.Pool DB
        +GetMovies(c *gin.Context)
        +GetMoviesbyID(c *gin.Context)
        +CreateMovie(c *gin.Context)
        +UpdateMovie(c *gin.Context)
        +DeleteMovie(c *gin.Context)
        +GetMovieReviews(c *gin.Context)
        +SubmitMovieReview(c *gin.Context)
    }

    class VenueController {
        -pgxpool.Pool DB
        +GetCities(c *gin.Context)
        +CreateCity(c *gin.Context)
        +GetTheaters(c *gin.Context)
        +CreateTheater(c *gin.Context)
        +UpdateTheater(c *gin.Context)
        +DeleteTheater(c *gin.Context)
        +GetScreens(c *gin.Context)
        +CreateScreen(c *gin.Context)
    }

    class ShowtimeController {
        -pgxpool.Pool DB
        -redis.Client RDB
        +CreateShowtime(c *gin.Context)
        +GetShowtimesbyMovie(c *gin.Context)
        +GetShowtimeSeats(c *gin.Context)
        +StreamSeats(c *gin.Context)
        +DeleteShowtime(c *gin.Context)
    }

    class BookingController {
        -pgxpool.Pool DB
        -redis.Client RDB
        +LockSeats(c *gin.Context)
        +ConfirmBooking(c *gin.Context)
        +GetMyBookings(c *gin.Context)
        +CancelBooking(c *gin.Context)
        +ReleaseBooking(c *gin.Context)
        -publishSeatUpdate(showtimeID string, seatIDs []string, status string)
    }

    Config --> MigrationRunner : provides DatabaseURL
    AuthController --> User : manages
    MovieController --> Movie : manages
    MovieController --> MovieReview : manages
    VenueController --> City : manages
    VenueController --> Theater : manages
    VenueController --> Screen : creates
    Screen "1" *-- "many" Seat : generates
    ShowtimeController --> ShowTime : manages
    ShowtimeController --> ShowtimeSeatView : serves
    BookingController --> Booking : manages
    BookingController --> ShowtimeSeatView : locks & updates
```

### 2.3 UML Sequence Diagram — Real-Time Seat Locking, SSE Broadcasting & Checkout Flow

```mermaid
sequenceDiagram
    actor UserA as User A (Browser)
    actor UserB as User B (Live Viewer)
    participant Gin as Go Gin API
    participant Redis as Redis (Locks & Pub/Sub)
    participant PG as PostgreSQL (pgxpool)

    %% Initial Load & SSE Subscription
    UserB->>Gin: GET /api/v1/showtimes/:id/stream (SSE)
    Gin->>Redis: SUBSCRIBE showtime:<id>
    UserA->>Gin: GET /api/v1/showtimes/:id/seats
    Gin->>PG: SELECT permanent seat statuses (AVAILABLE / BOOKED)
    Gin->>Redis: MGET seat_lock:<showtime_id>:<seat_id>...
    Gin-->>UserA: Merged live seat map

    %% Atomic Lock Acquisition
    UserA->>Gin: POST /api/v1/bookings/lock (seat_ids)
    Gin->>PG: Validate showtime ACTIVE & seats AVAILABLE
    loop For each requested seat
        Gin->>Redis: SET seat_lock:<showtime_id>:<seat_id> userA NX EX 600
    end

    alt Any seat already locked
        Gin->>Redis: DEL any partial locks acquired in this request
        Gin-->>UserA: 409 Conflict ("One or more seats already locked")
    else All locks acquired
        Gin->>Redis: SET pending_booking:<booking_id> JSON EX 600
        Gin->>Redis: PUBLISH showtime:<id> {status: "LOCKED", seat_ids}
        Redis-->>Gin: Pub/Sub message delivered
        Gin-->>UserB: SSE event: seat-update (Seats turn grey)
        Gin-->>UserA: 201 Created {booking_id, locked_until, total_amount}
    end

    %% Checkout & ACID Persistence
    UserA->>Gin: POST /api/v1/bookings/:id/confirm (payment_method, payment_ref)
    Gin->>Redis: GET pending_booking:<id> & verify seat_lock ownership
    Gin->>PG: BEGIN TRANSACTION
    Gin->>PG: INSERT INTO bookings (status = 'CONFIRMED')
    Gin->>PG: UPDATE showtime_seats SET status = 'BOOKED', booking_id = :id
    Gin->>PG: COMMIT
    Gin->>Redis: DEL seat_lock:* & pending_booking:<id>
    Gin->>Redis: PUBLISH showtime:<id> {status: "BOOKED", seat_ids}
    Gin-->>UserB: SSE event: seat-update (Seats marked booked)
    Gin-->>UserA: 200 OK (Booking Confirmed)
```

---

## 3. PostgreSQL Database Schema, Indexes & Migrations

The database runs on **PostgreSQL 18.7** using `gen_random_uuid()` primary keys across all domain tables (except `cities`, which uses an auto-incrementing `cities_id_seq` integer sequence) and enables the **`btree_gist`** extension for non-overlapping showtime scheduling.

### 3.1 Tables & Constraints Summary

| Table | Primary Key | Key Columns & Constraints | Foreign Keys & Cascade Rules |
| :--- | :--- | :--- | :--- |
| **`users`** | `id` (`uuid`) | `full_name`, `email` (`UNIQUE`), `password_hash`, `google_id` (`UNIQUE`), `avatar_url`, `auth_provider` (`'email'`), `role` (`'user'`) | — |
| **`cities`** | `id` (`integer` serial) | `name` (`UNIQUE`), `state`, `icon_url`, `is_popular` (`false`) | — |
| **`theaters`** | `id` (`uuid`) | `city_id`, `name`, `address`, `logo_url`, `status` (`'ACTIVE'`), `created_at` | `city_id` → `cities(id)` `ON DELETE CASCADE` |
| **`screens`** | `id` (`uuid`) | `theater_id`, `name`, `total_seats` | `theater_id` → `theaters(id)` `ON DELETE CASCADE` |
| **`seats`** | `id` (`uuid`) | `screen_id`, `row_label`, `seat_number`, `seat_type` (`'REGULAR'`), `UNIQUE(screen_id, row_label, seat_number)` | `screen_id` → `screens(id)` `ON DELETE CASCADE` |
| **`movies`** | `id` (`uuid`) | `title`, `description`, `certificate`, `poster_url`, `rating` (`numeric(3,1)`), `duration_mins`, `genres` (`text[]`), `languages` (`text[]`), `formats` (`text[]`), `section_tag`, `release_date`, `user_ratings` (`int`), `is_featured` (`false`) | — |
| **`movie_ratings`** | `id` (`uuid`) | `user_id`, `movie_id`, `rating` (`CHECK 1..10`), `UNIQUE(user_id, movie_id)` | `user_id` → `users(id)`, `movie_id` → `movies(id)` `ON DELETE CASCADE` |
| **`movie_reviews`** | `id` (`uuid`) | `user_id`, `movie_id`, `rating` (`CHECK 1..5`), `review_text`, `UNIQUE(user_id, movie_id)` | `user_id` → `users(id)`, `movie_id` → `movies(id)` `ON DELETE CASCADE` |
| **`showtimes`** | `id` (`uuid`) | `movie_id`, `screen_id`, `start_time`, `end_time`, `language`, `format`, `price` (`numeric(10,2)`), `tier_prices` (`jsonb`), `status` (`'ACTIVE'`), `EXCLUDE USING gist` (`no_overlapping_screen_showtimes`) | `movie_id` → `movies(id)`, `screen_id` → `screens(id)` `ON DELETE CASCADE` |
| **`showtime_seats`** | `id` (`uuid`) | `showtime_id`, `seat_id`, `booking_id`, `status` (`'AVAILABLE'`), `locked_by`, `locked_until`, `UNIQUE(showtime_id, seat_id)` | `showtime_id` → `showtimes(id)` `CASCADE`; `seat_id` → `seats(id)` `CASCADE`; `booking_id` → `bookings(id)` `SET NULL`; `locked_by` → `users(id)` `SET NULL` |
| **`bookings`** | `id` (`uuid`) | `user_id`, `showtime_id`, `total_amount` (`numeric(10,2)`), `status` (`'PENDING'`), `payment_method`, `payment_ref`, `created_at` | `user_id` → `users(id)`; `showtime_id` → `showtimes(id)` `ON DELETE CASCADE` |
| **`schema_migrations`** | `version` (`bigint`) | `dirty` (`boolean`) — automatically managed by `golang-migrate` | — |

### 3.2 Performance Indexes & Exclusion Constraints
- `idx_movies_section` on `movies(section_tag)` — accelerates home-page carousel segmentation (`latest`, `now_showing`, `trending`).
- `idx_showtimes_movie_time` on `showtimes(movie_id, start_time)` — speeds up chronological showtime queries per movie.
- `idx_showtime_seats_status` on `showtime_seats(showtime_id, status)` — optimizes seat-availability lookups and validation during lock creation.
- `idx_theaters_unique_city_address` (UNIQUE) on `theaters(city_id, lower(TRIM(address)))` — prevents duplicate theatre addresses within the same city.
- `no_overlapping_screen_showtimes` (`EXCLUDE USING gist`) on `showtimes` — guarantees no two `ACTIVE` showtimes overlap on the same `screen_id` using `tstzrange(start_time, end_time, '[)')`.

### 3.3 Automated Database Migrations (`golang-migrate`)

Schema creation and seed data are version-controlled inside `migrations/` and executed automatically on startup by `runMigrations(cfg.DatabaseURL)` in `main.go` before the Gin server starts listening:

- **`000001_init_schema.up.sql` / `.down.sql`** — Creates (or drops) the `btree_gist` extension, `cities_id_seq` sequence, all 11 application tables, primary keys, unique constraints, indexes, and foreign keys. Role-specific (`OWNER TO` / `GRANT`) and `psql` meta-commands (`\restrict` / `\unrestrict`) are stripped so the migration runs cleanly on any environment.
- **`000002_seed_data.up.sql` / `.down.sql`** — Seeds (or truncates via `TRUNCATE ... RESTART IDENTITY CASCADE`) sample cities, theaters, screens, seats, movies, showtimes, users, bookings, and reviews. Exported as plain-text SQL with **Use Column Inserts** (`INSERT INTO ... VALUES (...);`) in parent-before-child foreign-key order (compatible with `golang-migrate`'s PostgreSQL driver, which does not support `COPY ... FROM stdin;`).

> **Existing Production Databases (e.g., Render):** If a database already contains the 11 tables and seed data, run this once so `golang-migrate` skips re-running versions `1` and `2`:
> ```sql
> CREATE TABLE IF NOT EXISTS schema_migrations (
>     version bigint NOT NULL PRIMARY KEY,
>     dirty boolean NOT NULL
> );
> INSERT INTO schema_migrations (version, dirty) VALUES (2, false)
> ON CONFLICT (version) DO NOTHING;
> ```

---

## 4. End-to-End System Flows

### A. User Discovery & Showtime Browsing Flow

1. **City Context Initialization (`CityContext.jsx`):** On app boot, the frontend fetches `GET /api/v1/cities` and persists the user's selected city (`id`, `name`, `state`, `icon_url`) in `localStorage` (defaulting to the first available city).
2. **Movie Catalog (`Home.jsx` & `MoviesList.jsx`):** Fetches `GET /api/v1/movies` and segments movies by `section_tag` (`latest`, `now_showing`, `trending`, `upcoming`) while supporting client-side search and `languages` / `genres` array filtering.
3. **Movie Details & Reviews (`MovieDetails.jsx`):** Fetches movie metadata (`GET /movies/:id`), related movies, and user reviews (`GET /movies/:id/reviews`). Authenticated users can submit or update a 1–5 star review (`POST /movies/:id/reviews`), which upserts into `movie_reviews` and recalculates `movies.rating` and `movies.user_ratings` inside a PostgreSQL transaction.
4. **Theatre & Slot Filtering (`TheatreSelection.jsx`):** Queries `GET /movies/:id/showtimes?city_id=<id>`, groups active future showtimes by date and theatre, and filters by `language`, `format`, and time-of-day window (Morning, Afternoon, Evening).

### B. Real-Time Seat Selection & Atomic Locking Flow

1. **Initial Seat Map Load:** Navigating to `/showtimes/:id/seats` triggers `GET /api/v1/showtimes/:id/seats`. The backend queries permanent seat records (`AVAILABLE` or `BOOKED`) from PostgreSQL `showtime_seats` joined with `seats`, then runs a single Redis `MGET` across `seat_lock:<showtime_id>:<showtime_seat_id>` keys to overlay temporary `LOCKED` statuses in memory.
2. **Live SSE Subscription:** Simultaneously, `SeatSelection.jsx` opens an `EventSource` connection to `GET /api/v1/showtimes/:id/stream`. The Gin controller subscribes to Redis Pub/Sub channel `showtime:<id>` and streams `seat-update` events (with a 25-second `: ping` heartbeat to keep proxies alive).
3. **Atomic Lock Acquisition (`POST /api/v1/bookings/lock`):**
  - Validates the user's JWT via `AuthRequired` middleware and checks for duplicate seat IDs.
  - Verifies in PostgreSQL that the showtime is `ACTIVE`, in the future, and all selected seats are `AVAILABLE`, calculating `total_amount` server-side to prevent price tampering.
  - Loops through each requested seat and executes `rdb.SetNX(ctx, "seat_lock:<showtime_id>:<seat_id>", userID, 10*time.Minute)`. If *any* seat is already locked (`!acquired`), it immediately rolls back (`DEL`) all locks acquired in that request and returns `HTTP 409 Conflict`.
  - Generates a UUID in Go and stores the temporary session in Redis under `pending_booking:<booking_id>` with a 10-minute TTL—**without writing anything to PostgreSQL yet**.
  - Publishes `{"status": "LOCKED", "locked_until": ...}` to Redis Pub/Sub so all other open browsers immediately turn those seats grey.

### C. Checkout, Payment & Persistence Flow

1. **Countdown & Navigation Guard (`Checkout.jsx`):** Displays a live 10-minute countdown derived from `locked_until`. Intercepts browser Back (`popstate`) and link clicks with a "Cancel Transaction?" modal; confirming calls `POST /api/v1/bookings/:id/release` to delete the user's Redis locks and broadcast `AVAILABLE` over SSE.
2. **Payment & Atomic Confirmation (`POST /api/v1/bookings/:id/confirm`):**
  - Verifies `pending_booking:<id>` exists in Redis, belongs to `userID`, and every `seat_lock:<showtime_id>:<seat_id>` key is still owned by `userID`.
  - Opens a PostgreSQL transaction (`db.Begin`), inserts the confirmed row into `bookings` (`status = 'CONFIRMED'`, storing `payment_method` and `payment_ref`), updates `showtime_seats` (`status = 'BOOKED'`, `booking_id = <id>`), and commits.
  - Deletes the temporary Redis lock and pending booking keys, then publishes `{"status": "BOOKED"}` via Redis Pub/Sub.

### D. Booking History, Cancellation & Admin Operations Flow

- **Ticket Viewing & Cancellation (`MyBookings.jsx`):** `GET /api/v1/bookings/me` joins 7 tables (`bookings`, `showtimes`, `movies`, `screens`, `theaters`, `showtime_seats`, `seats`) using `LEFT JOIN` and `STRING_AGG` so cancelled tickets remain visible in history. Cancelling an upcoming booking (`POST /api/v1/bookings/:id/cancel`) updates `bookings.status = 'CANCELLED'`, resets `showtime_seats` back to `AVAILABLE`, and broadcasts the freed seats via SSE.
- **Admin Dashboard (`AdminDashboard.jsx`):** Protected by `AdminRequired` middleware (`role == "admin"`), enabling CRUD for Movies, Cities, and Theatres, automated Screen + Seat Grid generation (assigning `REGULAR`, `PRIME`, and `RECLINER` `seat_type` values by row index), and multi-slot Showtime scheduling.

---

## 5. Complete Feature Inventory

| Module | Features Implemented |
| :--- | :--- |
| **Database & Migrations** | 11 normalized PostgreSQL tables, `btree_gist` non-overlapping showtime exclusion constraint, automated startup migrations & seed data loading via `golang-migrate` (`up` / `down` SQL pairs). |
| **Authentication & Profiles** | Email/password registration (`bcrypt`), email login, Google One-Tap / OAuth Sign-In (`idtoken.Validate` + PostgreSQL `ON CONFLICT (email)` upsert), 7-day HS256 JWT issuance, `AuthRequired` & `AdminRequired` middlewares, profile viewing & editing (`full_name`, `avatar_url`). |
| **Movie Catalog & Reviews** | Home hero banner, live search bar, categorized carousels (`latest`, `now_showing`, `trending`), `/movies` filterable catalog (`languages`, `genres`, `formats`), movie details page, authenticated 1–5 star rating & text review upsert (`movie_reviews`) with automatic `movies.rating` & `user_ratings` recalculation. |
| **Venues & Showtimes** | Multi-city selector persisted in `localStorage`, theatre listing per `city_id`, date pill strip, language/format & time-of-day slot filters, automated screen creation with row-based `seat_type` tiering (`A–Z` rows, `REGULAR` / `PRIME` / `RECLINER`), automatic `showtime_seats` seeding on showtime creation. |
| **Concurrency & Real-Time** | Two-tier Redis + PostgreSQL seat state engine, atomic `SetNX` 10-minute seat locking with partial-lock rollback, zero-DB-write pending checkout cache, Redis Pub/Sub + Gin SSE live seat map updates with 25s heartbeat, automatic client-side lock expiry timer. |
| **Checkout & Tickets** | Live countdown timer, Back-button / route-change transaction guard with instant seat release (`POST /bookings/:id/release`), multi-tab payment modal (Card, Netbanking, UPI recording `payment_method` & `payment_ref`), atomic booking confirmation, upcoming vs. past booking history, perforated cinema ticket modal, upcoming booking cancellation with real-time seat release. |

---

## 6. Codebase Architecture & File-by-File Reference

### Backend Directory (`movie-booking-backend/`)

- **`main.go`**: Application entry point. Loads environment config, establishes the `pgxpool` PostgreSQL connection, runs **`runMigrations(cfg.DatabaseURL)`** via `golang-migrate`, initializes Redis, mounts the Gin router via `routes.SetupRouter`, and starts the HTTP server on `cfg.Port`.
- **`migrations/`**:
  - `000001_init_schema.up.sql` / `000001_init_schema.down.sql`: Versioned DDL schema creation & rollback for all 11 tables, `cities_id_seq`, and `btree_gist`.
  - `000002_seed_data.up.sql` / `000002_seed_data.down.sql`: Versioned seed data (`INSERT INTO ...`) and `TRUNCATE ... RESTART IDENTITY CASCADE` rollback.
- **`config/config.go`**: Loads `.env` via `godotenv` and populates the `Config` struct (`Port`, `DatabaseURL`, `JWTSecret`, `PayUKey`, `PayUSalt`, `PayUBaseURL`, `FrontendURL`, `GoogleClient`, `RedisAddr`) with sensible defaults.
- **`config/database.go`**: `ConnectDB(databaseUrl)` creates a `pgxpool.Pool` with a 5-second startup timeout and executes `pool.Ping` to fail fast if PostgreSQL is unreachable.
- **`config/redis.go`**: `InitRedis(addr)` initializes `*redis.Client` (`go-redis/v9`) and verifies connectivity via `Ping`.
- **`middleware/auth_middleware.go`**:
  - `AuthRequired(jwtSecret)`: Extracts `Bearer <token>` from the `Authorization` header, validates the HMAC signature and claims, and injects `userID` and `role` into `gin.Context`.
  - `AdminRequired()`: Checks `c.Get("role") == "admin"` and aborts with `403 Forbidden` otherwise.
- **`routes/routes.go`**: Configures CORS (`localhost:5173` and `FRONTEND_URL`), instantiates controllers, and mounts all `/api/v1` public, authenticated, and admin routes.
- **`controllers/auth_controller.go`**: Handles `Register`, `Login`, `GoogleLogin`, `GetMe`, and `UpdateMe`, generating HS256 JWTs via `generateJWT`.
- **`controllers/movie_controller.go`**: Handles `GetMovies` (with `section`, `language`, `genre` query filters), `GetMoviesbyID`, `CreateMovie`, `UpdateMovie`, `DeleteMovie`, `GetMovieReviews`, and `SubmitMovieReview`.
- **`controllers/venue_controller.go`**: Handles `GetCities`, `CreateCity`, `GetTheaters`, `CreateTheater`, `UpdateTheater`, `DeleteTheater`, `GetScreens`, and `CreateScreen`.
- **`controllers/showtime_controller.go`**: Handles `CreateShowtime` (validating RFC3339 timestamps and preventing past-date creation), `GetShowtimesbyMovie`, `GetShowtimeSeats`, `StreamSeats` (SSE endpoint streaming Redis Pub/Sub messages), and `DeleteShowtime`.
- **`controllers/booking_controller.go`**: Handles `LockSeats`, `ConfirmBooking`, `GetMyBookings`, `CancelBooking`, and `ReleaseBooking`, broadcasting every state transition (`LOCKED`, `BOOKED`, `AVAILABLE`) via `publishSeatUpdate`.
- **`models/user.go`**: Defines `User` struct and SQL queries (`CreateEmailUser`, `FindUserByEmail`, `FindUserByID`, `UpsertGoogleUser`, `UpdateUserProfile`).
- **`models/movie.go`**: Defines `Movie` and `MovieReview` structs, movie CRUD queries using PostgreSQL `TEXT[]` array filters (`$2 = ANY(languages)`), and transactional `UpsertMovieReview`.
- **`models/venue.go`**: Defines `City`, `Theater`, `Screen`, and `Seat` structs, plus `CreateScreenWithSeats` which atomically generates rows `A..Z` and assigns `REGULAR` (front half), `PRIME` (middle), and `RECLINER` (last 2 rows when `rowsCount >= 4`).
- **`models/showtime.go`**: Defines `ShowTime`, `ShowtimeWithVenue`, and `ShowtimeSeatView`. Implements transactional `CreateShowtime` (auto-seeding `showtime_seats`), `GetShowtimesbyMovie`, `GetShowtimeSeats` (merging Postgres status with Redis `MGET` locks), and `DeleteShowtime`.
- **`models/booking.go`**: Core concurrency & booking engine containing `LockSeatsAndCreateBooking` (Redis `SetNX` + rollback + `pending_booking` JSON cache), `ConfirmBooking` (Redis ownership check + Postgres ACID insert/update + Redis cleanup), `GetUserBookings` (7-table join), `CancelBooking`, and `ReleasePendingBooking`.

### Frontend Directory (`movie-booking-frontend/src/`)

- **`main.jsx` & `App.jsx`**: Wraps the app in `BrowserRouter`, `AuthProvider`, and `CityProvider`; defines `ProtectedRoute` and `AdminRoute` wrappers and all client routes (`/`, `/movies`, `/movies/:id`, `/movies/:id/showtimes`, `/showtimes/:id/seats`, `/checkout/:bookingId`, `/bookings`, `/profile`, `/admin`).
- **`api/axios.js`**: Creates the Axios instance pointing to `VITE_API_BASE_URL`, attaches JWT tokens on every request, and clears invalid tokens on `401` responses.
- **`context/AuthContext.jsx`**: Manages global `user` and `loading` state, restoring sessions via `GET /users/me` on mount and exposing `login`, `register`, `googleLogin`, and `logout`.
- **`context/CityContext.jsx`**: Fetches `/cities`, persists `selectedCity` in `localStorage`, and exposes `selectCity` and `refreshCities`.
- **`components/Navbar.jsx`, `AuthModal.jsx`, `Footer.jsx`**: Persistent navigation bar with city picker modal, Google GSI + Email authentication modal, role-aware user dropdown, and footer.
- **`pages/Home.jsx` & `MoviesList.jsx`**: Landing page with hero banner, floating search bar, section carousels, 4-step booking guide, and filterable full movie grid.
- **`pages/MovieDetails.jsx`**: Movie synopsis, metadata, interactive star-rating popover form, review cards, and related movies.
- **`pages/TheatreSelection.jsx`**: Date strip selector, language/time-slot filters, and grouped theatre cards with clickable showtime pills.
- **`pages/SeatSelection.jsx`**: Tier-grouped interactive seat grid (`RECLINER`, `PRIME`, `REGULAR`), live SSE `seat-update` listener, 1-second local lock-expiry sweeper, 10-seat selection cap, and `POST /bookings/lock` trigger.
- **`pages/Checkout.jsx`**: 10-minute countdown timer, Back-button/navigation transaction-cancellation guard (`POST /bookings/:id/release`), Card/Netbanking/UPI payment modal, and booking confirmation screen.
- **`pages/MyBookings.jsx`**: Tabbed Profile editor (`PUT /users/me`) and Booking History (split into Upcoming with countdown reminders & Cancel modal vs. Past), plus a perforated Cinema Ticket modal.
- **`pages/AdminDashboard.jsx`**: Complete 3-tab admin portal for Movie CRUD, Theatre & City CRUD + Screen/Seat generation, and multi-slot Showtime scheduling/archiving.

---

## 7. Complete REST & SSE API Reference

All endpoints are prefixed with `/api/v1`.

### Public Endpoints

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/health` | Service health check (`{"status": "ok"}`) |
| `POST` | `/auth/register` | Register with `full_name`, `email`, `password` (returns JWT + user) |
| `POST` | `/auth/login` | Authenticate with `email`, `password` (returns JWT + user) |
| `POST` | `/auth/google` | Verify Google `id_token` and upsert user (returns JWT + user) |
| `GET` | `/movies` | List movies (optional query params: `section`, `language`, `genre`) |
| `GET` | `/movies/:id` | Get single movie details |
| `GET` | `/movies/:id/reviews` | Fetch all user reviews for a movie |
| `GET` | `/cities` | List all configured cities |
| `GET` | `/theaters` | List theatres (optional query param: `city_id`) |
| `GET` | `/theaters/:id/screens` | List screens and seat capacities for a theatre |
| `GET` | `/movies/:id/showtimes` | List active future showtimes for a movie (`city_id`, `date`) |
| `GET` | `/showtimes/:id/seats` | Get seat map merged with live Redis lock states |
| `GET` | `/showtimes/:id/stream` | **SSE Stream** (`text/event-stream`) emitting `seat-update` events |

### Authenticated User Endpoints (`Authorization: Bearer <token>`)

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/users/me` | Fetch current authenticated user profile |
| `PUT` | `/users/me` | Update `full_name` and `avatar_url` |
| `POST` | `/movies/:id/reviews` | Submit or update a 1–5 star rating and `review_text` |
| `POST` | `/bookings/lock` | Atomically lock selected seats in Redis for 10 minutes |
| `POST` | `/bookings/:id/confirm` | Confirm payment (`payment_method`, `payment_ref`), persist booking in Postgres, and mark seats `BOOKED` |
| `POST` | `/bookings/:id/release` | Release pending Redis seat locks when abandoning checkout |
| `POST` | `/bookings/:id/cancel` | Cancel an upcoming confirmed booking and free seats |
| `GET` | `/bookings/me` | Fetch user's complete booking history across all tables |

### Admin-Only Endpoints (`Authorization: Bearer <token>` + `role: "admin"`)

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `POST` / `PUT` / `DELETE` | `/movies` & `/movies/:id` | Create, update, or delete movies |
| `POST` | `/cities` | Add a new city (enforces unique `name`) |
| `POST` / `PUT` / `DELETE` | `/theaters` & `/theaters/:id` | Create, update, or delete theatres |
| `POST` | `/theaters/:id/screens` | Create a screen and auto-generate `rows_count × seats_per_row` seats |
| `POST` / `DELETE` | `/showtimes` & `/showtimes/:id` | Schedule a new showtime (seeding `showtime_seats`) or delete/archive one |

---

## 8. Environment Configuration, Migrations & Local Setup

### Backend (`.env` in `movie-booking-backend/`)

```env
PORT=8080
DATABASE_URL=postgres://user:password@localhost:5432/movie_booking?sslmode=disable
REDIS_ADDR=localhost:6379
JWT_SECRET=your_super_secret_jwt_key
GOOGLE_CLIENT_ID=your_google_oauth_client_id.apps.googleusercontent.com
FRONTEND_URL=http://localhost:5173
```

*(Note: URL-encode special characters in your database password—for example, `@` becomes `%40`.)*

Run backend (automatically runs `000001_init_schema.up.sql` and `000002_seed_data.up.sql` on an empty database):

```bash
cd movie-booking-backend
go mod tidy
go run main.go
```

Expected startup output:
```text
Database migrations applied successfully
server started on port 8080...
```

### Adding Future Migrations

Never edit an already-applied migration file (`000001` or `000002`). To evolve the schema:
1. Create a new numbered pair in `migrations/`, e.g. `000003_add_coupon_codes.up.sql` and `000003_add_coupon_codes.down.sql`.
2. Write the forward SQL in `.up.sql` and the rollback SQL in `.down.sql`.
3. Restart the Go backend—`golang-migrate` will automatically apply only version `3`.

### Frontend (`.env` in `movie-booking-frontend/`)

```env
VITE_API_BASE_URL=http://localhost:8080/api/v1
VITE_GOOGLE_CLIENT_ID=your_google_oauth_client_id.apps.googleusercontent.com
```

Run frontend:

```bash
cd movie-booking-frontend
npm install
npm run dev
```