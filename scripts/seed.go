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
		client:  &http.Client{Timeout: 60 * time.Second},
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

	// 2. Ensure 16 Cities Exist
	seedCities := []map[string]string{
		{"name": "Noida", "state": "Uttar Pradesh"},
		{"name": "Greater Noida", "state": "Uttar Pradesh"},
		{"name": "Ghaziabad", "state": "Uttar Pradesh"},
		{"name": "Lucknow", "state": "Uttar Pradesh"},
		{"name": "Delhi", "state": "Delhi"},
		{"name": "Gurugram", "state": "Haryana"},
		{"name": "Faridabad", "state": "Haryana"},
		{"name": "Mumbai", "state": "Maharashtra"},
		{"name": "Pune", "state": "Maharashtra"},
		{"name": "Bengaluru", "state": "Karnataka"},
		{"name": "Hyderabad", "state": "Telangana"},
		{"name": "Chennai", "state": "Tamil Nadu"},
		{"name": "Kolkata", "state": "West Bengal"},
		{"name": "Jaipur", "state": "Rajasthan"},
		{"name": "Ahmedabad", "state": "Gujarat"},
		{"name": "Chandigarh", "state": "Chandigarh"},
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

	// 3. Seed 36 Theatres + Screens
	seedTheaters := []struct {
		City    string
		Name    string
		Address string
		Screens []string
	}{
		{"Noida", "PVR Logix City Centre", "Sector 32, Wave City Center, Noida", []string{"Audi 1 (IMAX)", "Audi 2 (4DX)"}},
		{"Noida", "INOX GIP Mall", "Sector 38A, Great India Place, Noida", []string{"Screen 1 (Dolby)", "Screen 2"}},
		{"Noida", "PVR Superplex Mall of India", "Sector 18, DLF Mall of India, Noida", []string{"IMAX Laser 1", "P[XL] Audi 2"}},
		{"Noida", "Cinepolis Spectrum Metro", "Sector 75, Spectrum Metro Mall, Noida", []string{"Audi 1", "Audi 2"}},
		{"Greater Noida", "Cinepolis Grand Venice", "Site IV, Surajpur Kasna Road, Greater Noida", []string{"Audi 1", "Audi 2"}},
		{"Greater Noida", "INOX Omaxe Connaught Place", "Beta II, Greater Noida", []string{"Screen 1", "Screen 2"}},
		{"Greater Noida", "PVR Gaur City Mall", "Sector 4, Gaur City 1, Greater Noida West", []string{"Audi 1 (Dolby)", "Audi 2"}},
		{"Ghaziabad", "PVR Pacific Mall", "Site 4, Sahibabad Industrial Area, Ghaziabad", []string{"Audi 1", "Audi 2"}},
		{"Ghaziabad", "Wave Cinemas Kaushambi", "Plot 1, Kaushambi, Ghaziabad", []string{"Platinum 1", "Audi 2"}},
		{"Lucknow", "PVR Phoenix Palassio", "Sector 7, Gomti Nagar Extension, Lucknow", []string{"IMAX Screen 1", "Luxe Audi 2"}},
		{"Lucknow", "INOX Lulu Mall", "Amar Shaheed Path, Golf City, Lucknow", []string{"Screen 1", "Screen 2"}},
		{"Delhi", "PVR Director's Cut Ambience", "Nelson Mandela Marg, Vasant Kunj, New Delhi", []string{"Lounge 1", "Lounge 2"}},
		{"Delhi", "Cinepolis DLF Avenue", "District Centre, Saket, New Delhi", []string{"Audi 1 (IMAX)", "Audi 2"}},
		{"Delhi", "PVR Vegas Dwarka", "Sector 14, Dwarka, New Delhi", []string{"IMAX Audi 1", "LUXE 2"}},
		{"Delhi", "INOX Nehru Place", "Nehru Place Metro Complex, New Delhi", []string{"Screen 1", "Screen 2"}},
		{"Delhi", "PVR Plaza Connaught Place", "H-Block, Connaught Place, New Delhi", []string{"Heritage Audi 1"}},
		{"Gurugram", "PVR Ambience Mall", "NH-8, Ambience Island, Gurugram", []string{"Gold Class 1", "IMAX Audi 2"}},
		{"Gurugram", "Cinepolis Airia Mall", "Sector 68, Sohna Road, Gurugram", []string{"Audi 1", "Audi 2"}},
		{"Gurugram", "INOX World Mark", "Sector 65, Golf Course Extension, Gurugram", []string{"Insignia 1", "Screen 2"}},
		{"Faridabad", "PVR Crown Interiorz", "Sector 35, Mathura Road, Faridabad", []string{"Audi 1", "Audi 2"}},
		{"Mumbai", "PVR ICON Phoenix Palladium", "High Street Phoenix, Lower Parel, Mumbai", []string{"IMAX Screen 1", "LUXE Screen 2"}},
		{"Mumbai", "INOX Megaplex Inorbit", "New Link Road, Malad West, Mumbai", []string{"Screen 1", "Screen 2"}},
		{"Mumbai", "Cinepolis Nexus Seawoods", "Sector 40, Nerul, Navi Mumbai", []string{"IMAX Audi 1", "4DX Audi 2"}},
		{"Mumbai", "Maison INOX Jio World Drive", "Bandra Kurla Complex, Mumbai", []string{"Maison 1", "Maison 2"}},
		{"Pune", "Cinepolis Seasons Mall", "Magarpatta City, Hadapsar, Pune", []string{"Audi 1", "Audi 2"}},
		{"Pune", "PVR Icon Pavilion", "Senapati Bapat Road, Shivajinagar, Pune", []string{"Audi 1", "Audi 2"}},
		{"Bengaluru", "PVR Orion Mall", "Dr Rajkumar Road, Rajajinagar, Bengaluru", []string{"IMAX Audi 1", "Audi 2"}},
		{"Bengaluru", "Cinepolis Nexus Shantiniketan", "ITPL Main Road, Whitefield, Bengaluru", []string{"IMAX Screen 1", "Audi 2"}},
		{"Bengaluru", "INOX Garuda Mall", "Magrath Road, Ashok Nagar, Bengaluru", []string{"Insignia 1", "Screen 2"}},
		{"Hyderabad", "AMB Cinemas", "Gachibowli - Miyapur Rd, Kondapur, Hyderabad", []string{"Screen 1 (Barco Laser)", "Screen 2"}},
		{"Hyderabad", "Prasads Multiplex", "NTR Gardens, Necklace Road, Hyderabad", []string{"PCX Screen 1", "Screen 2"}},
		{"Chennai", "SPI Palazzo Nexus Vijaya", "NSK Salai, Vadapalani, Chennai", []string{"IMAX 1", "Audi 2"}},
		{"Kolkata", "INOX South City Mall", "Prince Anwar Shah Road, Kolkata", []string{"Insignia 1", "Screen 2"}},
		{"Jaipur", "Raj Mandir Cinema", "Bhagwan Das Road, Panch Batti, Jaipur", []string{"Main Royal Auditorium"}},
		{"Ahmedabad", "PVR Acropolis", "Thaltej Cross Road, SG Highway, Ahmedabad", []string{"Audi 1", "Audi 2"}},
		{"Chandigarh", "PVR Elante Mall", "Industrial Area Phase I, Chandigarh", []string{"Audi 1 (Dolby)", "Audi 2"}},
	}

	createdTheaterCount := 0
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
			createdTheaterCount++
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
	fmt.Printf("Total new theatres created: %d\n", createdTheaterCount)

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

	// 5. Seed 25 Movies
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
			"title":         "Avengers: Endgame",
			"description":   "After the devastating events of Infinity War, the Avengers assemble once more to reverse Thanos' actions.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/or06FN3Dka5tukK1e9sl16pB3iy.jpg",
			"rating":        8.4,
			"duration_mins": 181,
			"genres":        []string{"Action", "Adventure", "Sci-Fi"},
			"languages":     []string{"English", "Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "3D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-12",
		},
		{
			"title":         "John Wick: Chapter 4",
			"description":   "John Wick uncovers a path to defeating The High Table, facing off against a new enemy with powerful alliances across the globe.",
			"certificate":   "A",
			"poster_url":    "https://image.tmdb.org/t/p/w500/vZloFAK7NmvMGKE7VkF5UHaz0I.jpg",
			"rating":        7.8,
			"duration_mins": 169,
			"genres":        []string{"Action", "Thriller"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "trending",
			"release_date":  "2026-11-29",
		},
		{
			"title":         "The Batman",
			"description":   "When a sadistic serial killer begins murdering key political figures in Gotham, Batman is forced to investigate the city's hidden corruption.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/74xTEgt7R36Fpooo50r9T25onhq.jpg",
			"rating":        7.8,
			"duration_mins": 176,
			"genres":        []string{"Action", "Thriller", "Drama"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-14",
		},
		{
			"title":         "RRR",
			"description":   "A fearless revolutionary and an officer in the British force join hands to chart a path of freedom against the despotic rulers.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/nEufeZlyAOLqO2brrs0yeF1lgXO.jpg",
			"rating":        7.8,
			"duration_mins": 187,
			"genres":        []string{"Action", "Drama", "Adventure"},
			"languages":     []string{"Telugu", "Hindi", "Tamil", "English"},
			"formats":       []string{"2D", "3D", "IMAX"},
			"section_tag":   "trending",
			"release_date":  "2026-11-22",
		},
		{
			"title":         "3 Idiots",
			"description":   "Two friends are searching for their long lost companion and revisit their college days and recall the memories of their friend.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/66A9MqXOyVFCssoloscw79z8Tew.jpg",
			"rating":        8.4,
			"duration_mins": 170,
			"genres":        []string{"Comedy", "Drama"},
			"languages":     []string{"Hindi"},
			"formats":       []string{"2D"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-19",
		},
		{
			"title":         "Jawan",
			"description":   "A high-octane action thriller which outlines the emotional journey of a man who is set to rectify the wrongs in the society.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/jFt1gS4BGHlK8xt76Y81Alp4dbt.jpg",
			"rating":        7.1,
			"duration_mins": 169,
			"genres":        []string{"Action", "Thriller"},
			"languages":     []string{"Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "latest",
			"release_date":  "2026-12-04",
		},
		{
			"title":         "Pathaan",
			"description":   "An Indian spy takes on the leader of a group of mercenaries who have nefarious plans to target his homeland.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/arf00BkwvXo0CFKbaD9OpqdE4Nu.jpg",
			"rating":        6.7,
			"duration_mins": 146,
			"genres":        []string{"Action", "Adventure", "Thriller"},
			"languages":     []string{"Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-26",
		},
		{
			"title":         "Dangal",
			"description":   "Former wrestler Mahavir Singh Phogat trains his daughters Geeta and Babita to become India's first world-class female wrestlers.",
			"certificate":   "U",
			"poster_url":    "https://image.tmdb.org/t/p/w500/p2lVhbMCb211aD4C22C1T5P7X6s.jpg",
			"rating":        8.3,
			"duration_mins": 161,
			"genres":        []string{"Drama", "Action"},
			"languages":     []string{"Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-17",
		},
		{
			"title":         "Parasite",
			"description":   "Greed and class discrimination threaten the newly formed symbiotic relationship between the wealthy Park family and the destitute Kim clan.",
			"certificate":   "A",
			"poster_url":    "https://image.tmdb.org/t/p/w500/7IiTTgloJzvGI1TAYymCfbfl3vT.jpg",
			"rating":        8.5,
			"duration_mins": 132,
			"genres":        []string{"Thriller", "Drama", "Comedy"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D"},
			"section_tag":   "latest",
			"release_date":  "2026-12-05",
		},
		{
			"title":         "Mad Max: Fury Road",
			"description":   "In a post-apocalyptic wasteland, a woman rebels against a tyrannical ruler in search for her homeland with the aid of a group of female prisoners.",
			"certificate":   "A",
			"poster_url":    "https://image.tmdb.org/t/p/w500/8tZYtuWezp8JbcsvHYO0O46tFbo.jpg",
			"rating":        8.1,
			"duration_mins": 120,
			"genres":        []string{"Action", "Adventure", "Sci-Fi"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "3D", "IMAX"},
			"section_tag":   "trending",
			"release_date":  "2026-12-02",
		},
		{
			"title":         "Blade Runner 2049",
			"description":   "Young Blade Runner K's discovery of a long-buried secret leads him to track down former Blade Runner Rick Deckard.",
			"certificate":   "A",
			"poster_url":    "https://image.tmdb.org/t/p/w500/gajva2L0rPYkEWjzgFlBXCAVBE5.jpg",
			"rating":        8.0,
			"duration_mins": 164,
			"genres":        []string{"Sci-Fi", "Drama", "Thriller"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-21",
		},
		{
			"title":         "The Martian",
			"description":   "An astronaut becomes stranded on Mars after his team assume him dead, and must rely on his ingenuity to find a way to signal to Earth.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/5BHuvQ6p9kfc091Z8RiFNhCwL4b.jpg",
			"rating":        8.0,
			"duration_mins": 144,
			"genres":        []string{"Sci-Fi", "Adventure", "Drama"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "3D"},
			"section_tag":   "latest",
			"release_date":  "2026-12-06",
		},
		{
			"title":         "Ford v Ferrari",
			"description":   "American car designer Carroll Shelby and driver Ken Miles battle corporate interference and the laws of physics to build a revolutionary race car.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/dR1Ju50iudrOh3YgfwkAU1g2HZe.jpg",
			"rating":        8.1,
			"duration_mins": 152,
			"genres":        []string{"Drama", "Action"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "now_showing",
			"release_date":  "2026-11-23",
		},
		{
			"title":         "Mission: Impossible - Dead Reckoning",
			"description":   "Ethan Hunt and his IMF team must track down a dangerous weapon before it falls into the wrong hands.",
			"certificate":   "UA",
			"poster_url":    "https://image.tmdb.org/t/p/w500/NNxYkU70HPurnNCSiCjYAmacwm.jpg",
			"rating":        7.7,
			"duration_mins": 163,
			"genres":        []string{"Action", "Thriller", "Adventure"},
			"languages":     []string{"English", "Hindi", "Tamil", "Telugu"},
			"formats":       []string{"2D", "IMAX", "4DX"},
			"section_tag":   "latest",
			"release_date":  "2026-12-07",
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
		{
			"title":         "Dune: Messiah",
			"description":   "Twelve years after becoming Emperor, Paul Atreides faces political conspiracies and the consequences of his holy war across the universe.",
			"certificate":   "UA",
			"poster_url":    "https://placehold.co/500x750/111827/e93578?text=Dune+Messiah",
			"rating":        0,
			"duration_mins": 162,
			"genres":        []string{"Sci-Fi", "Drama", "Adventure"},
			"languages":     []string{"English", "Hindi"},
			"formats":       []string{"2D", "IMAX"},
			"section_tag":   "upcoming",
			"release_date":  "2027-03-19",
		},
	}

	createdMovieCount := 0
	for _, m := range seedMovies {
		title := m["title"].(string)
		if existingMovieTitles[strings.ToLower(title)] {
			continue
		}
		st, raw, _ := api.do("POST", "/movies", m, nil)
		if st == 201 {
			createdMovieCount++
			fmt.Printf("Created movie: %s\n", title)
		} else {
			fmt.Printf("Skipped/failed movie %s (status %d): %s\n", title, st, string(raw))
		}
	}
	fmt.Printf("Total new movies created: %d\n", createdMovieCount)

	// 6. Schedule Showtimes Across Active Movies & Theatres for Dec 22, 2026 – Jan 7, 2027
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

	targetDates := []time.Time{
		time.Date(2026, time.December, 22, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 23, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 24, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 25, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 26, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 27, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 28, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 29, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 30, 0, 0, 0, 0, ist),
		time.Date(2026, time.December, 31, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 1, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 2, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 3, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 4, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 5, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 6, 0, 0, 0, 0, ist),
		time.Date(2027, time.January, 7, 0, 0, 0, 0, ist),
	}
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

			for dIdx, targetDay := range targetDates {
				for sIdx, sc := range screensResp.Screens {
					for slotIdx, hr := range slotHours {
						mov := activeMovies[(movieIdx+sIdx+dIdx+slotIdx)%len(activeMovies)]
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

	fmt.Printf("Done! Scheduled %d new showtimes for Dec 22, 2026 – Jan 7, 2027.\n", createdShowtimes)
}
