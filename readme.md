# Grab My Seat — Full-Stack Movie Ticket Reservation System

**Grab My Seat** is a full-stack movie ticket reservation system built with a **Go (Gin)** REST & Server-Sent Events (SSE) backend organized in a **domain-driven vertical slice architecture**, **PostgreSQL 18.7** (`pgxpool`) for ACID-compliant transactional persistence, **golang-migrate** for versioned schema & seed data migrations, **Redis** for atomic seat locking, Pub/Sub real-time broadcasting, and asynchronous background job queueing, **SendGrid** for transactional import notifications, and a **React 19 (Vite)** single-page frontend.

## Table of Contents

1. [Complete Technology Stack](#1-complete-technology-stack)
2. [System Architecture & Diagrams (ER, Class, User Flow)](#2-system-architecture--diagrams-er-class-user-flow)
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
- **Architecture:** Domain-Driven Vertical Slice Architecture (`booking`, `movie`, `showtime`, `user`, `venue`), each split cleanly into `handler.go` (thin HTTP transport), `service.go` (business logic & `ServiceError` mapping), `store.go` (PostgreSQL/Redis data access), `model.go` (structs & DTOs), and `routes.go`, paired with a dedicated background jobs package in `internal/jobs/` (`queue.go`, `worker.go`, `bulk_theaters.go`, `scheduler.go`)
- **Primary Database:** **PostgreSQL 18.7** accessed via **pgx/v5** connection pooling (`github.com/jackc/pgx/v5/pgxpool v5.13.0`) and `pgx.Batch` for batched bulk inserts
- **Database Migrations:** **golang-migrate** (`github.com/golang-migrate/migrate/v4`) with PostgreSQL and `file://` source drivers for automated, versioned schema and seed data execution on server startup
- **In-Memory Store, Queue & Real-Time Broker:** **Redis** via **go-redis/v9** (`github.com/redis/go-redis/v9 v9.24.0`) used for:
  - Atomic 10-minute seat locking (`SET NX EX`)
  - Temporary pending checkout session caching (`pending_booking:<id>`)
  - Live seat state overlay (`MGET`)
  - Real-time event broadcasting (`PUBLISH` / `SUBSCRIBE` on `showtime:<id>`)
  - Asynchronous bulk theater import queueing (`LPUSH` / `BRPOP` on `queue:bulk_theaters` via `internal/jobs/`)
- **Email & Notifications:** **SendGrid** (`github.com/sendgrid/sendgrid-go`) for sending bulk theater import summaries with conditional base64-encoded CSV error attachments (`theater_import_errors.csv`)
- **Authentication & Security:**
  - **JWT** (`github.com/golang-jwt/jwt/v5 v5.3.1`, HS256 signed tokens with 7-day expiry)
  - **Password Hashing:** `golang.org/x/crypto/bcrypt`
  - **Google OAuth 2.0 Verification:** `google.golang.org/api/idtoken` for server-side validation of Google Identity Services tokens
- **Configuration:** `github.com/joho/godotenv v1.5.1` (with PayU payment configuration keys `TEST_KEY`, `PAYU_SALT`, `PAYU_BASE_URL` and SendGrid keys `SENDGRID_API_KEY`, `SENDGRID_FROM_EMAIL` supported in `pkg/config`)

### Frontend (`movie-booking-frontend`)

- **Core Framework & Bundler:** **React `19.3.1`** (`react-dom 19.3.1`) powered by **Vite `8.3.6`** (`@vitejs/plugin-react` / Rolldown) and linted with **Oxlint `1.90.0`**
- **Routing:** **React Router DOM `7.18.6`** (client-side SPA routing with `ProtectedRoute`, `AdminRoute`, and Vercel SPA rewrite rules in `vercel.json`)
- **HTTP & Real-Time Streaming:**
  - **Axios `1.21.1`** with request/response interceptors for automatic `Bearer <token>` injection and `401` token cleanup
  - **Native `EventSource` API** for subscribing to backend SSE seat updates (`/showtimes/:id/stream`)
- **Icons & Identity:** **Lucide React `1.79.0`** and **Google Identity Services (`accounts.google.com/gsi/client`)**
- **Styling:** Custom CSS architecture in `src/index.css` using CSS variables, responsive grids, modals, perforated cinema ticket layout, and floating-label admin forms

---

## 2. System Architecture & Diagrams (ER, Class, User Flow)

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
        numeric user_ratings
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

    BULK_JOBS {
        uuid id PK
        varchar job_type
        varchar admin_email
        varchar status
        text file_path
        int total_rows
        int success_count
        int failed_count
        jsonb payload
        jsonb error_report
        timestamptz created_at
        timestamptz completed_at
    }

    SCHEMA_MIGRATIONS {
        bigint version PK
        boolean dirty
    }
```

### 2.2 Class Diagram (Vertical Slice Handlers, Services, Jobs, Mailer & Domain Models)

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
        +string SendGridAPIKey
        +string SendGridFromEmail
        +LoadConfig() Config
    }

    class ServiceError {
        +int Status
        +string Message
        +error Err
        +Error() string
        +Unwrap() error
    }

    class Mailer {
        -string apiKey
        -string fromEmail
        -string fromName
        +NewMailer(apiKey, fromEmail) *Mailer
        +SendBulkJobNotification(toEmail, summary) error
    }

    class JobWorker {
        -redis.Client rdb
        -map handlers
        +NewWorker(rdb) *Worker
        +Register(queueKey, handler)
        +Start(ctx)
        -listen(ctx, queueKey, handler)
    }

    class JobScheduler {
        -[]ScheduledTask tasks
        +NewScheduler() *Scheduler
        +Add(name, interval, fn)
        +Start(ctx)
    }

    class UserHandler {
        -UserService Service
        +Register(c *gin.Context)
        +Login(c *gin.Context)
        +GoogleLogin(c *gin.Context)
        +GetMe(c *gin.Context)
        +UpdateMe(c *gin.Context)
    }

    class UserService {
        -pgxpool.Pool DB
        -string JWTSecret
        -string GoogleClient
        +Register(ctx, req) (*AuthResult, error)
        +Login(ctx, req) (*AuthResult, error)
        +GoogleLogin(ctx, idToken) (*AuthResult, error)
        +GetMe(ctx, userID) (*User, error)
        +UpdateMe(ctx, userID, req) (*User, error)
    }

    class MovieHandler {
        -MovieService Service
        +GetMovies(c *gin.Context)
        +GetMovieByID(c *gin.Context)
        +CreateMovie(c *gin.Context)
        +UpdateMovie(c *gin.Context)
        +DeleteMovie(c *gin.Context)
        +SetFeaturedMovie(c *gin.Context)
        +GetMovieReviews(c *gin.Context)
        +SubmitMovieReview(c *gin.Context)
    }

    class MovieService {
        -pgxpool.Pool DB
        +GetMovies(ctx, section, language, genre, search, sortBy, limitStr, pageStr) (*MovieListResult, error)
        +GetMovieByID(ctx, id) (*Movie, error)
        +CreateMovie(ctx, req) (*Movie, error)
        +UpdateMovie(ctx, id, req) (*Movie, error)
        +DeleteMovie(ctx, id) error
        +SetFeaturedMovie(ctx, id) error
        +UpsertMovieReview(ctx, userID, movieID, rating, text) (float64, error)
    }

    class VenueHandler {
        -VenueService Service
        +GetCities(c *gin.Context)
        +CreateCity(c *gin.Context)
        +GetTheaters(c *gin.Context)
        +CreateTheater(c *gin.Context)
        +UpdateTheater(c *gin.Context)
        +DeleteTheater(c *gin.Context)
        +BulkUploadTheaters(c *gin.Context)
        +GetScreens(c *gin.Context)
        +CreateScreen(c *gin.Context)
    }

    class VenueService {
        -pgxpool.Pool DB
        -redis.Client RDB
        +GetCities(ctx) ([]City, error)
        +CreateCity(ctx, req) (*City, error)
        +GetTheaters(ctx, cityID) ([]Theater, error)
        +CreateTheater(ctx, req) (*Theater, error)
        +UpdateTheater(ctx, id, req) (*Theater, error)
        +DeleteTheater(ctx, id) error
        +CreateBulkTheaterJob(ctx, adminEmail, filePath) (string, error)
        +GetScreens(ctx, theaterID) ([]Screen, error)
        +CreateScreenWithSeats(ctx, theaterID, req) (*Screen, error)
    }

    class ShowtimeHandler {
        -ShowtimeService Service
        +CreateShowtime(c *gin.Context)
        +UpdateShowtime(c *gin.Context)
        +GetShowtimesbyMovie(c *gin.Context)
        +GetShowtimeSeats(c *gin.Context)
        +StreamSeats(c *gin.Context)
        +DeleteShowtime(c *gin.Context)
    }

    class ShowtimeService {
        -pgxpool.Pool DB
        -redis.Client RDB
        +CreateShowtime(ctx, req) (*ShowTime, error)
        +UpdateShowtime(ctx, showtimeID, req) (*ShowTime, error)
        +GetShowtimesbyMovie(ctx, movieID, rawCityID, rawDate, rawIncludePast) ([]ShowtimeWithVenue, error)
        +GetShowtimeSeats(ctx, showtimeID) (*ShowtimeWithVenue, []ShowtimeSeatView, error)
        +SubscribeSeats(ctx, showtimeID) *redis.PubSub
        +DeleteShowtime(ctx, showtimeID) error
    }

    class BookingHandler {
        -BookingService Service
        +LockSeats(c *gin.Context)
        +ConfirmBooking(c *gin.Context)
        +GetMyBookings(c *gin.Context)
        +CancelBooking(c *gin.Context)
        +ReleaseBooking(c *gin.Context)
        +VerifyTicket(c *gin.Context)
    }

    class BookingService {
        -pgxpool.Pool DB
        -redis.Client RDB
        +LockSeats(ctx, userID, rawShowtimeID, rawSeatIDs) (*Booking, error)
        +ConfirmBooking(ctx, userID, bookingID, rawPaymentMethod, rawPaymentRef) (*Booking, error)
        +GetMyBookings(ctx, userID) ([]UserBookingView, error)
        +CancelBooking(ctx, bookingID, userID) error
        +ReleaseBooking(ctx, bookingID, userID) (string, error)
        +VerifyTicket(ctx, ref) (*VerifiedTicket, error)
        -publishSeatUpdate(ctx, showtimeID, seatIDs, status, lockedUntil)
    }

    UserHandler --> UserService : delegates to
    MovieHandler --> MovieService : delegates to
    VenueHandler --> VenueService : delegates to
    VenueHandler ..> JobWorker : enqueues to queue:bulk_theaters
    JobWorker ..> Mailer : ProcessBulkTheaterJob uses
    ShowtimeHandler --> ShowtimeService : delegates to
    BookingHandler --> BookingService : delegates to

    UserService ..> ServiceError : returns
    MovieService ..> ServiceError : returns
    VenueService ..> ServiceError : returns
    ShowtimeService ..> ServiceError : returns
    BookingService ..> ServiceError : returns
```

### 2.3 User Flow Diagram (End-to-End Ticket Booking Journey)

```mermaid
flowchart TD
    Start([Open Grab My Seat]) --> CitySelect[Select City in Navbar]
    CitySelect --> Home[Browse Home Carousels / Movies List]
    Home --> Details[Open Movie Details Page]
    Details --> ReviewCheck{Want to review?}
    ReviewCheck -->|Yes, Logged In| PostReview[Submit 1–5 Star Review] --> Details
    ReviewCheck -->|No| Showtimes[Click Book Tickets → Select Date, Language & Time Slot]

    Showtimes --> SeatMap[Open Seat Selection Page]
    SeatMap --> SSE[Subscribe to Live SSE Updates]
    SeatMap --> PickSeats[Select up to 10 Available Seats]
    PickSeats --> AuthCheck{Logged In?}
    AuthCheck -->|No| AuthModal[Login / Register / Google OAuth] --> LockAPI
    AuthCheck -->|Yes| LockAPI[POST /bookings/lock]

    LockAPI --> LockOK{All Seats Acquired?}
    LockOK -->|No: 409 Conflict| SeatTaken[Rollback Partial Locks & Refresh Map] --> SeatMap
    LockOK -->|Yes: 201 Created| Checkout[Checkout Page with 10-Min Countdown]

    Checkout --> Decision{User Action}
    Decision -->|Abandon / Back| Release[POST /bookings/:id/release] --> Freed([Seats Freed Immediately via SSE])
    Decision -->|Timer Expires| Expired([Redis TTL Expires & Frees Seats])
    Decision -->|Pay & Confirm| ConfirmAPI[POST /bookings/:id/confirm]

    ConfirmAPI --> Confirmed[Booking Saved in PostgreSQL + Seats Marked BOOKED]
    Confirmed --> History[My Bookings & Perforated Ticket Modal]
    History --> CancelCheck{Cancel Upcoming?}
    CancelCheck -->|Yes| CancelAPI[POST /bookings/:id/cancel] --> CancelDone([Status CANCELLED & Seats Released via SSE])
    CancelCheck -->|No| Enjoy([Attend Movie!])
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
| **`movies`** | `id` (`uuid`) | `title`, `description`, `certificate`, `poster_url`, `rating` (`numeric(3,1)`), `duration_mins`, `genres` (`text[]`), `languages` (`text[]`), `formats` (`text[]`), `section_tag`, `release_date`, `user_ratings` (`numeric`), `is_featured` (`false`) | — |
| **`movie_ratings`** | `id` (`uuid`) | `user_id`, `movie_id`, `rating` (`CHECK 1..10`), `UNIQUE(user_id, movie_id)` | `user_id` → `users(id)`, `movie_id` → `movies(id)` `ON DELETE CASCADE` |
| **`movie_reviews`** | `id` (`uuid`) | `user_id`, `movie_id`, `rating` (`CHECK 1..5`), `review_text`, `UNIQUE(user_id, movie_id)` | `user_id` → `users(id)`, `movie_id` → `movies(id)` `ON DELETE CASCADE` |
| **`showtimes`** | `id` (`uuid`) | `movie_id`, `screen_id`, `start_time`, `end_time`, `language`, `format`, `price` (`numeric(10,2)`), `tier_prices` (`jsonb`), `status` (`'ACTIVE'`), `EXCLUDE USING gist` (`no_overlapping_screen_showtimes`) | `movie_id` → `movies(id)`, `screen_id` → `screens(id)` `ON DELETE CASCADE` |
| **`showtime_seats`** | `id` (`uuid`) | `showtime_id`, `seat_id`, `booking_id`, `status` (`'AVAILABLE'`), `locked_by`, `locked_until`, `UNIQUE(showtime_id, seat_id)` | `showtime_id` → `showtimes(id)` `CASCADE`; `seat_id` → `seats(id)` `CASCADE`; `booking_id` → `bookings(id)` `SET NULL`; `locked_by` → `users(id)` `SET NULL` |
| **`bookings`** | `id` (`uuid`) | `user_id`, `showtime_id`, `total_amount` (`numeric(10,2)`), `status` (`'PENDING'`), `payment_method`, `payment_ref`, `created_at` | `user_id` → `users(id)`; `showtime_id` → `showtimes(id)` `ON DELETE CASCADE` |
| **`bulk_jobs`** | `id` (`uuid`) | `job_type`, `admin_email`, `status` (`'PENDING'`), `file_path` (`text`), `total_rows`, `success_count`, `failed_count`, `payload` (`jsonb`), `error_report` (`jsonb`), `created_at`, `completed_at` | — |
| **`schema_migrations`** | `version` (`bigint`) | `dirty` (`boolean`) — automatically managed by `golang-migrate` | — |

### 3.2 Performance Indexes & Exclusion Constraints
- `idx_movies_section` on `movies(section_tag)` — accelerates home-page carousel segmentation (`latest`, `now_showing`, `trending`, `upcoming`).
- `idx_showtimes_movie_time` on `showtimes(movie_id, start_time)` — speeds up chronological showtime queries per movie.
- `idx_showtime_seats_status` on `showtime_seats(showtime_id, status)` — optimizes seat-availability lookups and validation during lock creation.
- `idx_theaters_unique_city_address` (UNIQUE) on `theaters(city_id, lower(TRIM(address)))` — prevents duplicate theatre addresses within the same city.
- `no_overlapping_screen_showtimes` (`EXCLUDE USING gist`) on `showtimes` — guarantees no two `ACTIVE` showtimes overlap on the same `screen_id` using `tstzrange(start_time, end_time, '[)')`.

### 3.3 Automated Database Migrations (`golang-migrate`)

Schema creation and seed data are version-controlled inside `migrations/` and executed automatically on startup by `cmd/main.go` before the Gin server starts listening:

- **`000001_init_schema.up.sql` / `.down.sql`** — Creates (or drops) the `btree_gist` extension, `cities_id_seq` sequence, all 12 application tables, primary keys, unique constraints, indexes, and foreign keys.
- **`000002_seed_data.up.sql` / `.down.sql`** — Seeds (or truncates via `TRUNCATE ... RESTART IDENTITY CASCADE`) sample cities, theaters, screens, seats, movies, showtimes, users, bookings, and reviews using `INSERT INTO ... VALUES (...);`.
- **`000003_add_bulk_jobs.up.sql` / `.down.sql`** — Adds (or drops) the `file_path TEXT` column on `bulk_jobs` so uploaded CSVs are referenced by local disk path rather than storing the full CSV payload as JSONB in PostgreSQL.

---

## 4. End-to-End System Flows

### A. User Discovery & Showtime Browsing Flow

1. **City Context Initialization (`CityContext.jsx`):** Fetches `GET /api/v1/cities` and persists the selected city in `localStorage`.
2. **Movie Catalog (`Home.jsx` & `MoviesList.jsx`):** Calls `GET /api/v1/movies` with optional `section`, `language`, `genre`, `search`, `sort_by`, `limit`, and `page` query parameters for carousels and paginated browsing.
3. **Movie Details & Reviews (`MovieDetails.jsx`):** Fetches movie metadata, related movies, and user reviews. Authenticated users can submit/update a 1–5 star review (`POST /movies/:id/reviews`), which upserts into `movie_reviews` and recalculates `movies.user_ratings` inside a PostgreSQL transaction.
4. **Theatre & Slot Filtering (`TheatreSelection.jsx`):** Queries `GET /movies/:id/showtimes?city_id=<id>&date=<YYYY-MM-DD>`, groups active future showtimes by date and theatre, and filters by `language`, `format`, and time-of-day window.

### B. Real-Time Seat Selection & Atomic Locking Flow

1. **Initial Seat Map Load:** `GET /api/v1/showtimes/:id/seats` merges permanent PostgreSQL seat statuses (`AVAILABLE` / `BOOKED`) with live Redis locks (`MGET seat_lock:<showtime_id>:<seat_id>...`).
2. **Live SSE Subscription:** `SeatSelection.jsx` opens an `EventSource` to `GET /api/v1/showtimes/:id/stream` subscribed to Redis Pub/Sub channel `showtime:<id>` (25-second `: ping` heartbeat).
3. **Atomic Lock Acquisition (`POST /api/v1/bookings/lock`):**
  - Validates JWT and deduplicates requested seat IDs.
  - Verifies showtime is `ACTIVE` and in the future (`start_time > NOW()`), calculates total using `resolveTierPrice`.
  - Locks each seat with `SETNX` (10-minute TTL); rolls back all partial locks on Redis error or `409 Conflict`.
  - Stores `pending_booking:<booking_id>` in Redis (zero PostgreSQL writes) and broadcasts `LOCKED` over Pub/Sub.

### C. Checkout, Payment & Persistence Flow

> **Demo Disclaimer:** Checkout uses a **mock/test payment flow** for portfolio demonstration—no real payments or card details are collected.

1. **Countdown & Navigation Guard (`Checkout.jsx`):** Live 10-minute countdown derived from `locked_until`. Leaving mid-checkout calls `POST /api/v1/bookings/:id/release` to immediately delete Redis locks and broadcast `AVAILABLE`.
2. **Mock Payment & Atomic Confirmation (`POST /api/v1/bookings/:id/confirm`):**
  - Verifies `pending_booking:<id>` and every `seat_lock` key still belong to `userID`.
  - Runs `InsertConfirmedBookingTx` in PostgreSQL to insert `bookings` (`CONFIRMED`) and update `showtime_seats` (`BOOKED`) where `status = 'AVAILABLE'`.
  - Deletes temporary Redis keys and broadcasts `BOOKED` over Pub/Sub.

### D. Booking History, Cancellation & Admin Operations Flow

- **Ticket Viewing & Cancellation (`MyBookings.jsx`):** `GET /api/v1/bookings/me` joins **8 tables** (`bookings`, `showtimes`, `movies`, `screens`, `theaters`, `cities`, `showtime_seats`, `seats`) using `LEFT JOIN` on seat tables so cancelled bookings stay visible in history. Cancelling an upcoming booking (`POST /api/v1/bookings/:id/cancel`) resets `showtime_seats` to `AVAILABLE` and broadcasts the freed seats via SSE.
- **Public Ticket Verification:** `GET /api/v1/bookings/verify/:ref` resolves a booking by `payment_ref` or booking UUID.
- **Admin Dashboard (`AdminDashboard.jsx`):** Protected by `AdminRequired`, enabling CRUD for Movies (plus featuring a single hero movie via `PATCH /movies/:id/featured`), Cities, Theatres, tiered Screen + Seat Grid generation, and multi-slot Showtime scheduling/updating/deletion.

### E. Bulk Theater CSV Upload & Async Streaming Worker Flow

1. **Frontend Submission (`AdminDashboard.jsx`):** Admin clicks **`+ Bulk Upload CSV`**, selects a `.csv` file (`city_id,name,address,logo_url`), enters a notification email, and submits `multipart/form-data` to `POST /api/v1/theaters/bulk-upload`.
2. **Streaming Disk Upload & Queueing (`BulkUploadTheaters` in `internal/venue/handler.go`):**
  - Validates `email` and the uploaded `file`.
  - Creates `./uploads` (`os.MkdirAll("./uploads", 0o755)`) and generates a unique path `./uploads/<uuid>.csv`.
  - Streams the CSV directly to disk via `io.Copy` (`O(1)` memory—no in-memory `ReadAll`) and immediately closes the file handle.
  - Inserts a `PENDING` job into PostgreSQL `bulk_jobs (job_type, admin_email, status, file_path)` via `vc.Service.CreateBulkTheaterJob` / `store.go` (storing only the local file path).
  - Calls `jobs.Enqueue(ctx, vc.Service.RDB, jobs.QueueBulkTheaters, jobID)` to push `jobID` onto Redis list `queue:bulk_theaters` via `LPUSH`.
  - Cleans up the temp file on any DB or Redis failure and immediately returns **`202 Accepted`** with `job_id` and `status: "PENDING"`.
3. **Background Worker & Batched Processing (`internal/jobs/worker.go` → `internal/jobs/bulk_theaters.go`):**
  - In `cmd/main.go`, `jobs.NewWorker(rdb)` registers `jobs.ProcessBulkTheaterJob` on `jobs.QueueBulkTheaters` and starts a goroutine that blocks on `BRPOP queue:bulk_theaters` (with 2-second retry on transient Redis errors and graceful exit on context cancellation).
  - `ProcessBulkTheaterJob` atomically claims the job (`UPDATE bulk_jobs SET status = 'PROCESSING' WHERE id = $1 AND status = 'PENDING' RETURNING admin_email, file_path`).
  - Registers `defer os.Remove(filePath)` **before** opening the file and calling `defer f.Close()` so LIFO execution closes the file handle before deleting `./uploads/<uuid>.csv`.
  - Streams rows one at a time via `csv.NewReader(f).Read()` (discarding the header row), validating `city_id`, `name`, `address`, and optional `logo_url`.
  - Buffers valid rows in slices of **`1,000`** and flushes them via **`pgx.Batch`** (`pgPool.SendBatch`), sending 1,000 inserts per database round-trip while checking each `br.Exec()` result individually so one bad row never rolls back the other 999.
  - Missing or blank `logo_url` values are converted to `NULL` via `NULLIF($4, '')` and fall back to a dark circular acronym badge on the frontend.
  - Failed rows are translated into readable messages (`23505` duplicate theater, `23503` invalid `city_id`) via `formatBulkRowError` and written to an in-memory CSV buffer.
  - Updates `bulk_jobs` with `status` (`COMPLETED`, `COMPLETED_WITH_ERRORS`, or `FAILED`), `total_rows`, `success_count`, `failed_count`, and `completed_at`.
4. **SendGrid Notification (`pkg/mailer/mailer.go`):** Always emails the summary to `admin_email`:
  - **All rows succeeded (`failedCount == 0`):** Sends a summary email with **no CSV attachment**.
  - **Errors occurred (`failedCount > 0`):** Base64-encodes and attaches `theater_import_errors.csv` containing **only the failed rows and their error reasons**.

---

## 5. Complete Feature Inventory

| Module | Features Implemented |
| :--- | :--- |
| **Database & Migrations** | 12 normalized PostgreSQL tables (including `bulk_jobs` with `file_path`), `btree_gist` non-overlapping showtime exclusion constraint, automated startup migrations & seed data loading via `golang-migrate` (`up` / `down` SQL pairs). |
| **Authentication & Profiles** | Email/password registration (`bcrypt`), email login, Google One-Tap / OAuth Sign-In (`idtoken.Validate` + PostgreSQL `ON CONFLICT (email)` upsert), 7-day HS256 JWT issuance, `AuthRequired` & `AdminRequired` middlewares, profile viewing & editing. |
| **Movie Catalog & Reviews** | Home hero banner (`is_featured`), live search, sorting & pagination (`limit`, `page`), categorized carousels (`latest`, `now_showing`, `trending`, `upcoming`), movie details, authenticated 1–5 star rating & text review upsert with automatic `user_ratings` recalculation. |
| **Venues, Bulk Upload & Showtimes** | Multi-city selector persisted in `localStorage`, theatre listing per `city_id`, streaming disk-based bulk CSV theatre import (`io.Copy` to `./uploads/<uuid>.csv`, `O(1)` memory) processed by `internal/jobs/` Redis queue worker (`LPUSH`/`BRPOP`) in 1,000-row `pgx.Batch` inserts with automatic LIFO temp-file cleanup, SendGrid summary emails, and conditional `theater_import_errors.csv` attachments; date strip, language/format & time-of-day filters, tiered screen creation (`BASIC` / `PRIME` / `RECLINER`), IST-normalized showtime scheduling with 20-minute buffer and collision detection (`23P01`), automatic `showtime_seats` seeding. |
| **Concurrency & Real-Time** | Two-tier Redis + PostgreSQL seat state engine, atomic `SetNX` 10-minute seat locking with partial-lock rollback, zero-DB-write pending checkout cache, Redis Pub/Sub + Gin SSE live seat map updates with 25s heartbeat. |
| **Checkout & Tickets** | Live countdown timer, Back-button / route-change guard with instant seat release, mock/test checkout confirmation flow (demo only; no real payment data collected), atomic booking confirmation, upcoming vs. past booking history, perforated ticket modal, ticket verification endpoint, upcoming booking cancellation with real-time seat release. |

---

## 6. Codebase Architecture & File-by-File Reference

### Backend Directory (`movie-booking-backend/`)

```text
movie-booking-backend/
├── cmd/
│   ├── main.go                 # Entry point: loads config, connects DB/Redis, runs migrations, wires jobs.NewWorker & server
│   └── api/
│       └── api.go              # Gin engine setup, CORS, and domain route registration
├── internal/
│   ├── db/
│   │   ├── db.go               # PostgreSQL pgxpool connection helper
│   │   └── redis.go            # Redis go-redis/v9 client initialization
│   ├── jobs/                   # Shared background job infrastructure:
│   │   ├── queue.go            # QueueBulkTheaters constant & Enqueue (LPUSH) helper
│   │   ├── worker.go           # Reusable Redis BRPOP consumer with 2s retry & graceful shutdown
│   │   ├── bulk_theaters.go    # ProcessBulkTheaterJob (streaming CSV, pgx.Batch 1000, LIFO cleanup, SendGrid) & formatBulkRowError
│   │   └── scheduler.go        # Periodic ticker scheduler
│   ├── user/                   # handler.go, service.go, store.go, model.go, routes.go
│   ├── movie/                  # handler.go, service.go, store.go, model.go, routes.go
│   ├── venue/                  # handler.go, service.go, store.go, model.go, routes.go
│   ├── showtime/               # handler.go, service.go, store.go, model.go, routes.go
│   └── booking/                # handler.go, service.go, store.go, model.go, routes.go
├── pkg/
│   ├── config/                 # Environment config loader (.env)
│   ├── mailer/                 # mailer.go — SendGrid client & bulk job notification emails with CSV attachment
│   ├── middleware/             # AuthRequired (JWT) & AdminRequired middlewares
│   └── security/               # Password hashing / JWT helpers
├── migrations/
│   ├── 000001_init_schema.up.sql / .down.sql
│   ├── 000002_seed_data.up.sql / .down.sql
│   └── 000003_add_bulk_jobs.up.sql / .down.sql
├── uploads/                    # Ephemeral temp directory for streamed bulk CSVs (auto-created & auto-cleaned)
└── scripts/
    └── seed.go                 # Concurrent HTTP API seeder for cities, theatres, movies & showtimes (Dec 22, 2026 – Jan 7, 2027)
```

**Vertical Slice Pattern (repeated in `user`, `movie`, `venue`, `showtime`, `booking`):**
- **`handler.go`** — Thin Gin HTTP handlers that bind requests, delegate to `Service`, and call `writeServiceError` to map `*ServiceError` to HTTP status codes (in `venue/handler.go`, `BulkUploadTheaters` also streams uploaded CSVs to `./uploads/<uuid>.csv`, enqueues jobs via `jobs.Enqueue`, and cleans up orphan files on error).
- **`service.go`** — Business logic, input sanitization, validation, Redis orchestration, Pub/Sub publishing, and mapping DB/Redis errors to `*ServiceError`.
- **`store.go`** — Pure PostgreSQL (`pgxpool`) and Redis (`go-redis/v9`) queries and transactions (including `CreateBulkTheaterJob` in `venue/store.go`).
- **`model.go`** — Domain structs, request/response DTOs, and view models.
- **`routes.go`** — Registers public, authenticated, and admin routes for that slice on `/api/v1`.

### Frontend Directory (`movie-booking-frontend/src/`)

- **`main.jsx` & `App.jsx`**: Wraps the app in `BrowserRouter`, `AuthProvider`, and `CityProvider`; defines `ProtectedRoute` and `AdminRoute` wrappers and all client routes.
- **`api/axios.js`**: Axios instance targeting `VITE_API_BASE_URL` with JWT header injection and `401` cleanup.
- **`context/AuthContext.jsx`**: Manages `user` / `loading` state and exposes `login`, `register`, `googleLogin`, and `logout`.
- **`context/CityContext.jsx`**: Fetches `/cities`, persists `selectedCity` in `localStorage`.
- **`components/Navbar.jsx`, `AuthModal.jsx`, `Footer.jsx`**: Navigation bar with city picker, Google GSI + Email auth modal, role-aware dropdown, and footer.
- **`pages/Home.jsx` & `MoviesList.jsx`**: Hero banner, floating search bar, section carousels, and filterable/paginated movie catalog.
- **`pages/MovieDetails.jsx`**: Synopsis, metadata, interactive star-rating review form, and related movies.
- **`pages/TheatreSelection.jsx`**: Date strip, language/time-slot filters, and grouped theatre cards with showtime pills.
- **`pages/SeatSelection.jsx`**: Tier-grouped seat grid, live SSE `seat-update` listener, lock-expiry sweeper, 10-seat cap, and `POST /bookings/lock`.
- **`pages/Checkout.jsx`**: 10-minute countdown, Back-button transaction guard (`POST /bookings/:id/release`), mock/test checkout confirmation flow with demo disclaimer banner, and confirmation screen.
- **`pages/MyBookings.jsx`**: Profile editor and Booking History (Upcoming & Past) with perforated cinema ticket modal.
- **`pages/AdminDashboard.jsx`**: 4-tab admin portal for **Movies**, **Theatres** (including **`+ Bulk Upload CSV`** modal), **Manage Cities**, and **Showtime Scheduling**.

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
| `GET` | `/movies` | List movies (`section`, `language`, `genre`, `search`, `sort_by`, `limit`, `page`) |
| `GET` | `/movies/:id` | Get single movie details |
| `GET` | `/movies/:id/reviews` | Fetch all user reviews for a movie |
| `GET` | `/cities` | List all configured cities |
| `GET` | `/theaters` | List theatres (optional query param: `city_id`) |
| `GET` | `/theaters/:id/screens` | List screens and seat capacities for a theatre |
| `GET` | `/movies/:id/showtimes` | List active future showtimes for a movie (`city_id`, `date`, `include_past`) |
| `GET` | `/showtimes/:id/seats` | Get seat map merged with live Redis lock states |
| `GET` | `/showtimes/:id/stream` | **SSE Stream** (`text/event-stream`) emitting `seat-update` events |
| `GET` | `/bookings/verify/:ref` | Verify a ticket by `payment_ref` or booking UUID |

### Authenticated User Endpoints (`Authorization: Bearer <token>`)

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `GET` | `/users/me` | Fetch current authenticated user profile |
| `PUT` | `/users/me` | Update `full_name` and `avatar_url` |
| `POST` | `/movies/:id/reviews` | Submit or update a 1–5 star rating and `review_text` |
| `POST` | `/bookings/lock` | Atomically lock selected seats in Redis for 10 minutes |
| `POST` | `/bookings/:id/confirm` | Confirm mock/test checkout (`payment_method`, `payment_ref`), persist booking in Postgres, and mark seats `BOOKED` |
| `POST` | `/bookings/:id/release` | Release pending Redis seat locks when abandoning checkout |
| `POST` | `/bookings/:id/cancel` | Cancel an upcoming confirmed booking and free seats |
| `GET` | `/bookings/me` | Fetch user's complete booking history across all 8 joined tables |

### Admin-Only Endpoints (`Authorization: Bearer <token>` + `role: "admin"`)

| Method | Endpoint | Description |
| :--- | :--- | :--- |
| `POST` / `PUT` / `DELETE` | `/movies` & `/movies/:id` | Create, update, or delete movies |
| `PATCH` | `/movies/:id/featured` | Atomically set a movie as the single featured hero movie |
| `POST` | `/cities` | Add a new city (enforces unique `name`) |
| `POST` / `PUT` / `DELETE` | `/theaters` & `/theaters/:id` | Create, update, or delete theatres |
| `POST` | `/theaters/bulk-upload` | Stream CSV (`multipart/form-data`: `file`, `email`) to `./uploads/<uuid>.csv`, create `bulk_jobs` row, enqueue async Redis job via `jobs.Enqueue`, return `202 Accepted` with `job_id` |
| `POST` | `/theaters/:id/screens` | Create a screen and auto-generate tiered seats |
| `POST` / `PUT` / `DELETE` | `/showtimes` & `/showtimes/:id` | Schedule, update, or delete showtimes (auto-seeding `showtime_seats`) |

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
SENDGRID_API_KEY=your_sendgrid_api_key
SENDGRID_FROM_EMAIL=your_verified_sender_email
```

Run backend (automatically runs `000001_init_schema.up.sql`, `000002_seed_data.up.sql`, and `000003_add_bulk_jobs.up.sql` on an empty database; requires Redis running on port `6379`):

```bash
cd movie-booking-backend
go mod tidy
go run ./cmd
```

Expected startup output:
```text
Database migrations applied successfully
[jobs] Worker listening on queue: queue:bulk_theaters
server started on port 8080...
```

### Seeding Sample Showtimes (`scripts/seed.go`)

`scripts/seed.go` seeds sample cities, theatres, movies, and showtimes for **Dec 22, 2026 – Jan 7, 2027**. It defaults to the deployed Render API (`https://grab-my-seat-backend.onrender.com/api/v1`) unless `API_URL` is overridden.

```powershell
$env:ADMIN_EMAIL="your-admin-email"
$env:ADMIN_PASSWORD="your-admin-password"
go run ./scripts/seed.go
```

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