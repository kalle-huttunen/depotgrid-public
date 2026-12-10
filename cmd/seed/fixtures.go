package main

type studioSeed struct {
	ID          string
	Slug        string
	DisplayName string
	CountryCode string
}

type gameSeed struct {
	ID              string
	StudioID        string
	Slug            string
	Title           string
	Tagline         string
	Description     string
	Genres          []string
	CoverSeed       string
	EURCents        int64
	USDCents        int64
	GBPCents        int64
	DiscountPct     int
	CampaignName    string
	PositiveRatings int
	TotalRatings    int
	Headline        string
	Recommended     []string
	CurrentPlayers  int
	Peak24hPlayers  int
}

var fictionalStudios = []studioSeed{
	{ID: "studio-northwind", Slug: "northwind-foundry", DisplayName: "Northwind Foundry", CountryCode: "FI"},
	{ID: "studio-kaldera", Slug: "kaldera-interactive", DisplayName: "Kaldera Interactive", CountryCode: "IS"},
	{ID: "studio-baltic", Slug: "baltic-clockwork", DisplayName: "Baltic Clockwork", CountryCode: "EE"},
	{ID: "studio-vespera", Slug: "vespera-atelier", DisplayName: "Vespera Atelier", CountryCode: "NO"},
}

var fictionalGames = []gameSeed{
	{
		ID:              "game-karelian-signal",
		StudioID:        "studio-northwind",
		Slug:            "karelian-signal",
		Title:           "Karelian Signal",
		Tagline:         "Sub-zero shortwave telemetry and relay defense across boreal ridges.",
		Description:     "Maintain autonomous relay towers through geomagnetic storms, triangulate anomalous shortwave bursts, and route power across isolated snowbound substations.",
		Genres:          []string{"Survival", "Tactical"},
		CoverSeed:       "aurora-teal-01",
		EURCents:        2999,
		USDCents:        3199,
		GBPCents:        2599,
		DiscountPct:     40,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 412,
		TotalRatings:    438,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"frostline-express", "orbital-salvage"},
		CurrentPlayers:  1840,
		Peak24hPlayers:  3290,
	},
	{
		ID:              "game-ironveil-tactics",
		StudioID:        "studio-kaldera",
		Slug:            "ironveil-tactics",
		Title:           "Ironveil Tactics",
		Tagline:         "Turn-based volcanic mech skirmishes with deterministic ballistic physics.",
		Description:     "Command modular walker squads across shifting basalt calderas where every ricochet, heat sink vent, and elevation line alters the battlefield.",
		Genres:          []string{"Tactical", "Strategy"},
		CoverSeed:       "basalt-amber-02",
		EURCents:        3499,
		USDCents:        3699,
		GBPCents:        2999,
		DiscountPct:     30,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 689,
		TotalRatings:    740,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"karelian-signal", "amber-foundry"},
		CurrentPlayers:  2415,
		Peak24hPlayers:  4120,
	},
	{
		ID:              "game-orbital-salvage",
		StudioID:        "studio-vespera",
		Slug:            "orbital-salvage",
		Title:           "Orbital Salvage",
		Tagline:         "Zero-G hull cutting, thruster delta-v budgeting, and shipyard auctions.",
		Description:     "Deconstruct derelict freighters in high inclination orbits, depressurize compartments safely, and ferry recovered reactors back to drydock.",
		Genres:          []string{"Simulation", "Sci-Fi"},
		CoverSeed:       "orbital-cobalt-03",
		EURCents:        2499,
		USDCents:        2699,
		GBPCents:        2199,
		DiscountPct:     50,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 530,
		TotalRatings:    590,
		Headline:        "Very Positive",
		Recommended:     []string{"amber-foundry", "midnight-switchyard"},
		CurrentPlayers:  1120,
		Peak24hPlayers:  1980,
	},
	{
		ID:              "game-frostline-express",
		StudioID:        "studio-northwind",
		Slug:            "frostline-express",
		Title:           "Frostline Express",
		Tagline:         "Diesel-electric timetable dispatching across arctic single-track corridors.",
		Description:     "Coordinate passing sidings, snowplow consists, and interlocking signals under blizzard visibility constraints.",
		Genres:          []string{"Simulation", "Strategy"},
		CoverSeed:       "frost-cyan-04",
		EURCents:        1999,
		USDCents:        2199,
		GBPCents:        1749,
		DiscountPct:     25,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 295,
		TotalRatings:    318,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"midnight-switchyard", "karelian-signal"},
		CurrentPlayers:  780,
		Peak24hPlayers:  1340,
	},
	{
		ID:              "game-sunken-astrolabe",
		StudioID:        "studio-vespera",
		Slug:            "sunken-astrolabe",
		Title:           "Sunken Astrolabe",
		Tagline:         "Bathymetric cartography and bathysphere expeditions in fjord trenches.",
		Description:     "Map uncharted abyssal ridges using sonar sweeps, balance hull ballast pressure, and decode brass navigational instruments.",
		Genres:          []string{"Exploration", "Puzzle"},
		CoverSeed:       "abyss-emerald-05",
		EURCents:        2199,
		USDCents:        2399,
		GBPCents:        1899,
		DiscountPct:     0,
		CampaignName:    "",
		PositiveRatings: 184,
		TotalRatings:    205,
		Headline:        "Very Positive",
		Recommended:     []string{"glass-archipelago", "karelian-signal"},
		CurrentPlayers:  410,
		Peak24hPlayers:  690,
	},
	{
		ID:              "game-amber-foundry",
		StudioID:        "studio-baltic",
		Slug:            "amber-foundry",
		Title:           "Amber Foundry",
		Tagline:         "High-throughput pneumatic factory pipelines and logic-gate kilns.",
		Description:     "Design zero-bottleneck pneumatic conveyors, tune PID kiln controllers, and export precision optical lenses across maritime routes.",
		Genres:          []string{"Simulation", "Automation"},
		CoverSeed:       "kiln-copper-06",
		EURCents:        2799,
		USDCents:        2999,
		GBPCents:        2449,
		DiscountPct:     20,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 910,
		TotalRatings:    965,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"orbital-salvage", "frostline-express"},
		CurrentPlayers:  3190,
		Peak24hPlayers:  5040,
	},
	{
		ID:              "game-glass-archipelago",
		StudioID:        "studio-kaldera",
		Slug:            "glass-archipelago",
		Title:           "Glass Archipelago",
		Tagline:         "Wind-vector trimaran sailing and acoustic lighthouse puzzles.",
		Description:     "Trim sails against shifting coastal thermals and align harmonic fresnel beacons across volcanic skerries.",
		Genres:          []string{"Exploration", "Puzzle"},
		CoverSeed:       "skerry-indigo-07",
		EURCents:        1699,
		USDCents:        1799,
		GBPCents:        1499,
		DiscountPct:     0,
		CampaignName:    "",
		PositiveRatings: 152,
		TotalRatings:    168,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"sunken-astrolabe", "frostline-express"},
		CurrentPlayers:  295,
		Peak24hPlayers:  540,
	},
	{
		ID:              "game-midnight-switchyard",
		StudioID:        "studio-baltic",
		Slug:            "midnight-switchyard",
		Title:           "Midnight Switchyard",
		Tagline:         "Hump-yard freight classification and relay-interlocking debugging.",
		Description:     "Sort multi-cut freight manifests under tight departure windows and diagnose relay logic faults before gridlock spreads.",
		Genres:          []string{"Simulation", "Puzzle"},
		CoverSeed:       "yard-slate-08",
		EURCents:        1899,
		USDCents:        1999,
		GBPCents:        1649,
		DiscountPct:     35,
		CampaignName:    "Autumn Engine Sale",
		PositiveRatings: 340,
		TotalRatings:    372,
		Headline:        "Overwhelmingly Positive",
		Recommended:     []string{"frostline-express", "amber-foundry"},
		CurrentPlayers:  640,
		Peak24hPlayers:  1150,
	},
}
