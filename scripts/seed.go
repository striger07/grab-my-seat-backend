package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func getBaseURL() string {
	if u := strings.TrimSpace(os.Getenv("API_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://grab-my-seat-backend.onrender.com/api/v1"
}

type apiClient struct {
	baseURL string
	token   string
	client  *http.Client
}

func (a *apiClient) do(method, path string, body any, out any) (int, []byte, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, a.baseURL+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_ = json.Unmarshal(respBytes, out)
	}
	return resp.StatusCode, respBytes, nil
}

func main() {
	email := strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))
	password := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if email == "" || password == "" {
		fmt.Println("Set ADMIN_EMAIL and ADMIN_PASSWORD environment variables before running.")
		os.Exit(1)
	}

	targetURL := getBaseURL()
	fmt.Printf("Target API: %s\n", targetURL)

	api := &apiClient{
		baseURL: targetURL,
		client:  &http.Client{Timeout: 45 * time.Second},
	}

	// 1. Login as Admin
	var loginResp struct {
		Token string `json:"token"`
	}
	status, raw, err := api.do("POST", "/auth/login", map[string]string{
		"email":    email,
		"password": password,
	}, &loginResp)
	if err != nil || status != 200 || loginResp.Token == "" {
		fmt.Printf("Login failed (status %d): %s %v\n", status, string(raw), err)
		os.Exit(1)
	}
	api.token = loginResp.Token
	fmt.Println("Authenticated as admin.")

	// 2. Ensure Cities Exist
	seedCities := []map[string]string{
		{"name": "Noida", "state": "Uttar Pradesh"},
		{"name": "Greater Noida", "state": "Uttar Pradesh"},
		{"name": "Delhi", "state": "Delhi"},
		{"name": "Gurugram", "state": "Haryana"},
		{"name": "Mumbai", "state": "Maharashtra"},
		{"name": "Bengaluru", "state": "Karnataka"},
		{"name": "Hyderabad", "state": "Telangana"},
		{"name": "Pune", "state": "Maharashtra"},
	}

	for _, c := range seedCities {
		st, _, _ := api.do("POST", "/cities", c, nil)
		if st == 201 {
			fmt.Printf("Created city: %s (%s)\n", c["name"], c["state"])
		}
	}

	var citiesResp struct {
		Cities []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"cities"`
	}
	_, _, _ = api.do("GET", "/cities", nil, &citiesResp)
	cityIDByName := map[string]int{}
	for _, c := range citiesResp.Cities {
		cityIDByName[strings.ToLower(strings.TrimSpace(c.Name))] = c.ID
	}

	// 3. Seed Theatres + Screens
	seedTheaters := []struct {
		City    string
		Name    string
		Address string
		Screens []string
	}{
		{"Noida", "PVR Logix City Centre", "Sector 32, Wave City Center, Noida", []string{"Audi 1 (IMAX)", "Audi 2 (4DX)"}},
		{"Noida", "INOX GIP Mall", "Sector 38A, Great India Place, Noida", []string{"Screen 1 (Dolby)", "Screen 2"}},
		{"Greater Noida", "Cinepolis Grand Venice", "Site IV, Surajpur Kasna Road, Greater Noida", []string{"Audi 1", "Audi 2"}},
		{"Delhi", "PVR Director's Cut Ambience", "Nelson Mandela Marg, Vasant Kunj, New Delhi", []string{"Lounge 1", "Lounge 2"}},
		{"Delhi", "Cinepolis DLF Avenue", "District Centre, Saket, New Delhi", []string{"Audi 1 (IMAX)", "Audi 2"}},
		{"Gurugram", "PVR Ambience Mall", "NH-8, Ambience Island, Gurugram", []string{"Gold Class 1", "IMAX Audi 2"}},
		{"Mumbai", "PVR ICON Phoenix Palladium", "High Street Phoenix, Lower Parel, Mumbai", []string{"IMAX Screen 1", "LUXE Screen 2"}},
		{"Mumbai", "INOX Megaplex Inorbit", "New Link Road, Malad West, Mumbai", []string{"Screen 1", "Screen 2"}},
		{"Bengaluru", "PVR Orion Mall", "Dr Rajkumar Road, Rajajinagar, Bengaluru", []string{"IMAX Audi 1", "Audi 2"}},
		{"Hyderabad", "AMB Cinemas", "Gachibowli - Miyapur Rd, Kondapur, Hyderabad", []string{"Screen 1 (Barco Laser)", "Screen 2"}},
		{"Pune", "Cinepolis Seasons Mall", "Magarpatta City, Hadapsar, Pune", []string{"Audi 1", "Audi 2"}},
	}

	for _, th := range seedTheaters {
		cID, ok := cityIDByName[strings.ToLower(th.City)]
		if !ok {
			continue
		}
		var createdTh struct {
			Theater struct {
				ID string `json:"id"`
			} `json:"theater"`
		}
		st, _, _ := api.do("POST", "/theaters", map[string]any{
			"city_id": cID,
			"name":    th.Name,
			"address": th.Address,
			"status":  "ACTIVE",
		}, &createdTh)

		if st == 201 && createdTh.Theater.ID != "" {
			fmt.Printf("Created theatre: %s (%s)\n", th.Name, th.City)
			for _, scName := range th.Screens {
				_, _, _ = api.do("POST", "/theaters/"+createdTh.Theater.ID+"/screens", map[string]any{
					"name":          scName,
					"rows_count":    10,
					"seats_per_row": 12,
					"tiers": []map[string]any{
						{"label": "BASIC", "rows_count": 4, "seats_per_row": 12},
						{"label": "PRIME", "rows_count": 4, "seats_per_row": 12},
						{"label": "RECLINER", "rows_count": 2, "seats_per_row": 10},
					},
				}, nil)
			}
		}
	}

	// 4. Fetch Existing Movies to Avoid Duplicates
	var existingMoviesResp struct {
		Movies []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"movies"`
	}
	_, _, _ = api.do("GET", "/movies", nil, &existingMoviesResp)
	existingMovieTitles := map[string]bool{}
	for _, m := range existingMoviesResp.Movies {
		existingMovieTitles[strings.ToLower(strings.TrimSpace(m.Title))] = true
	}

	// 5. Seed Movies
	seedMovies := []map[string]any{
		{
			"title":         "Dune: Part Two",
			"description":   "Paul Atreides unites with Chani and the Fremen while seeking revenge against the conspirators who destroyed his family.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/1pdfLvkbY9ohJlCjQH2CZjjYVvJ.jpg",
			"rating":        8.6,
			"duration_mins": 166,
			"genres":        []string{"Sci-Fi", "Adventure", "Drama"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-15",
		},
		{
			"title":         "Interstellar (IMAX Re-Release)",
			"description":   "A team of explorers travel through a wormhole in space in an attempt to ensure humanity's survival.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/gEU2QniE6E77NI6lCU6MxlNBvIx.jpg",
			"rating":        8.7,
			"duration_mins": 169,
			"genres":        []string{"Sci-Fi", "Drama", "Adventure"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"IMAX", "2D"},
			"section_tag":   "trending",
			"release_date":  "2026-11-20",
		},
		{
			"title":         "The Dark Knight",
			"description":   "Batman raises the stakes in his war on crime against the Joker in Gotham City.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/qJ2tW6WMUDux911r6m7haRef0WH.jpg",
			"rating":        9.0,
			"duration_mins": 152,
			"genres":        []string{"Action", "Thriller", "Drama"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-10",
		},
		{
			"title":         "Oppenheimer",
			"description":   "The story of American scientist J. Robert Oppenheimer and his role in the development of the atomic bomb.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/8Gxv8gSFCU0XGDykEGv7zR1n2ua.jpg",
			"rating":        8.4,
			"duration_mins": 180,
			"genres":        []string{"Drama", "Thriller"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "latest",
			"release_date":  "2026-12-01",
		},
		{
			"title":         "Spider-Man: Across the Spider-Verse",
			"description":   "Miles Morales catapults across the Multiverse, where he encounters a team of Spider-People charged with protecting its existence.",
			"certificate":   "U",
			"poster_url":    "https://image.tmdb.org/t/p/w500/8Vt6mWEReuy4Of61Lnj5Xj704m8.jpg",
			"rating":        8.6,
			"duration_mins": 140,
			"genres":        []string{"Action", "Adventure", "Sci-Fi"},
			"languages":     []string{"English", "Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "3D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-28",
		},
		{
			"title":         "Inception",
			"description":   "A thief who steals corporate secrets through dream-sharing technology is given the inverse task of planting an idea.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/edv5CZvWj09upOsy2Y6IwDhK8bt.jpg",
			"rating":        8.8,
			"duration_mins": 148,
			"genres":        []string{"Action", "Sci-Fi", "Thriller"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "trending",
			"release_date":  "2026-11-25",
		},
		{
			"title":         "Top Gun: Maverick",
			"description":   "After thirty years, Maverick is still pushing the envelope as a top naval aviator.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/62HCnUTziyWcpDaBO2i1DX17ljH.jpg",
			"rating":        8.3,
			"duration_mins": 130,
			"genres":        []string{"Action", "Drama"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX", "4DX"},
			"section_tag":   "latest",
			"release_date":  "2026-12-03",
		},
		{
			"title":         "Avatar: The Way of Water",
			"description":   "Jake Sully lives with his newfound family formed on the extrasolar moon Pandora.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/t6HIqrRAclMCA60NsSmeqe9RmNV.jpg",
			"rating":        7.6,
			"duration_mins": 192,
			"genres":        []string{"Sci-Fi", "Adventure", "Action"},
			"languages":     []string{"English", "Hindi", "Tamil", "Telugu"},
			"formats":       []string{"3D", "IMAX", "2D"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-18",
		},
		{
			"title":         "Project Hail Mary",
			"description":   "An astronaut wakes up on a spaceship with amnesia and must save Earth from an extinction-level solar threat.",
			"certificate":   "UA",
			"poster_url":    "https://placehold.co/500x750/111827/e93578?text=Project+Hail+Mary",
			"rating":        0,
			"duration_mins": 155,
			"genres":        []string{"Sci-Fi", "Adventure", "Thriller"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "upcoming",
			"release_date":  "2027-01-15",
		},
		{
			"title":         "The Odyssey",
			"description":   "Epic mythological action adventure following Odysseus on his perilous journey home after the Trojan War.",
			"certificate":   "UA",
			"poster_url":    "https://placehold.co/500x750/111827/e93578?text=The+Odyssey",
			"rating":        0,
			"duration_mins": 165,
			"genres":        []string{"Action", "Adventure", "Drama"},
			"languages":     []string{"English", "Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "upcoming",
			"release_date":  "2027-02-12",
		},
	}

	for _, m := range seedMovies {
		title := m["title"].(string)
		if existingMovieTitles[strings.ToLower(title)] {
			continue
		}
		st, raw, _ := api.do("POST", "/movies", m, nil)
		if st == 201 {
			fmt.Printf("Created movie: %s\n", title)
		} else {
			fmt.Printf("Skipped/failed movie %s (status %d): %s\n", title, st, string(raw))
		}
	}

	// 6. Schedule Showtimes Across Active Movies & Theatres for Today + Next 2 Days
	_, _, _ = api.do("GET", "/movies", nil, &existingMoviesResp)
	var theatersResp struct {
		Theaters []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"theaters"`
	}
	_, _, _ = api.do("GET", "/theaters", nil, &theatersResp)

	activeMovies := existingMoviesResp.Movies

	ist, _ := time.LoadLocation("Asia/Kolkata")
	if ist == nil {
		ist = time.FixedZone("IST", 5*3600+30*60)
	}
	now := time.Now().In(ist)
	slotHours := []int{11, 15, 19, 22}
	createdShowtimes := 0

	if len(activeMovies) > 0 {
		movieIdx := 0
		for _, th := range theatersResp.Theaters {
			if strings.ToUpper(th.Status) != "ACTIVE" {
				continue
			}
			var screensResp struct {
				Screens []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"screens"`
			}
			_, _, _ = api.do("GET", "/theaters/"+th.ID+"/screens", nil, &screensResp)
			if len(screensResp.Screens) == 0 {
				continue
			}

			for dayOffset := 0; dayOffset < 3; dayOffset++ {
				targetDay := now.AddDate(0, 0, dayOffset)
				for sIdx, sc := range screensResp.Screens {
					mov := activeMovies[(movieIdx+sIdx)%len(activeMovies)]
					for _, hr := range slotHours {
						startDT := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), hr, 30, 0, 0, ist)
						if startDT.Before(now.Add(30 * time.Minute)) {
							continue
						}
						st, _, _ := api.do("POST", "/showtimes", map[string]any{
							"movie_id":   mov.ID,
							"screen_id":  sc.ID,
							"start_time": startDT.UTC().Format(time.RFC3339),
							"language":   "English",
							"format":     "2D",
							"price":      220,
							"tier_prices": map[string]float64{
								"BASIC":    220,
								"PRIME":    340,
								"RECLINER": 550,
							},
						}, nil)
						if st == 201 {
							createdShowtimes++
						}
					}
				}
			}
			movieIdx++
		}
	}

	fmt.Printf("Done! Scheduled %d new showtimes.\n", createdShowtimes)
}
