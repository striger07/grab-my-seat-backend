CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

CREATE TABLE public.bookings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    showtime_id uuid NOT NULL,
    total_amount numeric(10,2) NOT NULL,
    status character varying(20) DEFAULT 'PENDING'::character varying NOT NULL,
    payment_method character varying(30),
    payment_ref character varying(100),
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.cities (
    id integer NOT NULL,
    name character varying(100) NOT NULL,
    state character varying(100) NOT NULL,
    icon_url text,
    is_popular boolean DEFAULT false NOT NULL
);

CREATE SEQUENCE public.cities_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.cities_id_seq OWNED BY public.cities.id;

CREATE TABLE public.movie_ratings (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    movie_id uuid NOT NULL,
    rating numeric(3,1) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT movie_ratings_rating_check CHECK (((rating >= (1)::numeric) AND (rating <= (10)::numeric)))
);

CREATE TABLE public.movie_reviews (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    movie_id uuid NOT NULL,
    rating integer NOT NULL,
    review_text text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT movie_reviews_rating_check CHECK (((rating >= 1) AND (rating <= 5)))
);

CREATE TABLE public.movies (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    title character varying(200) NOT NULL,
    description text,
    certificate character varying(10),
    poster_url text NOT NULL,
    rating numeric(3,1) DEFAULT 0.0,
    duration_mins integer NOT NULL,
    genres text[] DEFAULT '{}'::text[] NOT NULL,
    languages text[] NOT NULL,
    formats text[] NOT NULL,
    section_tag character varying(50) NOT NULL,
    release_date date NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    user_ratings integer DEFAULT 0 NOT NULL,
    is_featured boolean DEFAULT false NOT NULL
);

CREATE TABLE public.screens (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    theater_id uuid NOT NULL,
    name character varying(150) NOT NULL,
    total_seats integer NOT NULL
);

CREATE TABLE public.seats (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    screen_id uuid NOT NULL,
    row_label character varying(5) NOT NULL,
    seat_number integer NOT NULL,
    seat_type character varying(20) DEFAULT 'REGULAR'::character varying NOT NULL
);

CREATE TABLE public.showtime_seats (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    showtime_id uuid NOT NULL,
    seat_id uuid NOT NULL,
    booking_id uuid,
    status character varying(20) DEFAULT 'AVAILABLE'::character varying NOT NULL,
    locked_by uuid,
    locked_until timestamp with time zone
);

CREATE TABLE public.showtimes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    movie_id uuid NOT NULL,
    screen_id uuid NOT NULL,
    start_time timestamp with time zone NOT NULL,
    language character varying(50) NOT NULL,
    format character varying(20) NOT NULL,
    price numeric(10,2) NOT NULL,
    status character varying(20) DEFAULT 'ACTIVE'::character varying NOT NULL,
    end_time timestamp with time zone,
    tier_prices jsonb DEFAULT '{}'::jsonb NOT NULL
);

CREATE TABLE public.theaters (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    city_id integer NOT NULL,
    name character varying(100) NOT NULL,
    address text NOT NULL,
    logo_url text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    status character varying(20) DEFAULT 'ACTIVE'::character varying NOT NULL
);

CREATE TABLE public.users (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    full_name character varying(100) NOT NULL,
    email character varying(255) NOT NULL,
    password_hash text,
    google_id character varying(255),
    avatar_url text,
    auth_provider character varying(20) DEFAULT 'email'::character varying NOT NULL,
    role character varying(20) DEFAULT 'user'::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE ONLY public.cities ALTER COLUMN id SET DEFAULT nextval('public.cities_id_seq'::regclass);

ALTER TABLE ONLY public.bookings ADD CONSTRAINT bookings_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.cities ADD CONSTRAINT cities_name_key UNIQUE (name);
ALTER TABLE ONLY public.cities ADD CONSTRAINT cities_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.movie_ratings ADD CONSTRAINT movie_ratings_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.movie_ratings ADD CONSTRAINT movie_ratings_user_id_movie_id_key UNIQUE (user_id, movie_id);
ALTER TABLE ONLY public.movie_reviews ADD CONSTRAINT movie_reviews_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.movie_reviews ADD CONSTRAINT movie_reviews_user_id_movie_id_key UNIQUE (user_id, movie_id);
ALTER TABLE ONLY public.movies ADD CONSTRAINT movies_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.showtimes ADD CONSTRAINT no_overlapping_screen_showtimes EXCLUDE USING gist (screen_id WITH =, tstzrange(start_time, end_time, '[)'::text) WITH &&) WHERE (((status)::text = 'ACTIVE'::text));
ALTER TABLE ONLY public.screens ADD CONSTRAINT screens_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.seats ADD CONSTRAINT seats_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.seats ADD CONSTRAINT seats_screen_id_row_label_seat_number_key UNIQUE (screen_id, row_label, seat_number);
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_showtime_id_seat_id_key UNIQUE (showtime_id, seat_id);
ALTER TABLE ONLY public.showtimes ADD CONSTRAINT showtimes_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.theaters ADD CONSTRAINT theaters_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.users ADD CONSTRAINT users_email_key UNIQUE (email);
ALTER TABLE ONLY public.users ADD CONSTRAINT users_google_id_key UNIQUE (google_id);
ALTER TABLE ONLY public.users ADD CONSTRAINT users_pkey PRIMARY KEY (id);

CREATE INDEX idx_movies_section ON public.movies USING btree (section_tag);
CREATE INDEX idx_showtime_seats_status ON public.showtime_seats USING btree (showtime_id, status);
CREATE INDEX idx_showtimes_movie_time ON public.showtimes USING btree (movie_id, start_time);
CREATE UNIQUE INDEX idx_theaters_unique_city_address ON public.theaters USING btree (city_id, lower(TRIM(BOTH FROM address)));

ALTER TABLE ONLY public.bookings ADD CONSTRAINT bookings_showtime_id_fkey FOREIGN KEY (showtime_id) REFERENCES public.showtimes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.bookings ADD CONSTRAINT bookings_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.movie_ratings ADD CONSTRAINT movie_ratings_movie_id_fkey FOREIGN KEY (movie_id) REFERENCES public.movies(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.movie_ratings ADD CONSTRAINT movie_ratings_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.movie_reviews ADD CONSTRAINT movie_reviews_movie_id_fkey FOREIGN KEY (movie_id) REFERENCES public.movies(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.movie_reviews ADD CONSTRAINT movie_reviews_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.screens ADD CONSTRAINT screens_theater_id_fkey FOREIGN KEY (theater_id) REFERENCES public.theaters(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.seats ADD CONSTRAINT seats_screen_id_fkey FOREIGN KEY (screen_id) REFERENCES public.screens(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_booking_id_fkey FOREIGN KEY (booking_id) REFERENCES public.bookings(id) ON DELETE SET NULL;
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_locked_by_fkey FOREIGN KEY (locked_by) REFERENCES public.users(id) ON DELETE SET NULL;
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_seat_id_fkey FOREIGN KEY (seat_id) REFERENCES public.seats(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.showtime_seats ADD CONSTRAINT showtime_seats_showtime_id_fkey FOREIGN KEY (showtime_id) REFERENCES public.showtimes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.showtimes ADD CONSTRAINT showtimes_movie_id_fkey FOREIGN KEY (movie_id) REFERENCES public.movies(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.showtimes ADD CONSTRAINT showtimes_screen_id_fkey FOREIGN KEY (screen_id) REFERENCES public.screens(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.theaters ADD CONSTRAINT theaters_city_id_fkey FOREIGN KEY (city_id) REFERENCES public.cities(id) ON DELETE CASCADE;