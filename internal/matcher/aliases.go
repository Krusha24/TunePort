package matcher

// Catalog spellings, not inferred from track titles or past user decisions.
// Only use complete names: a substring may refer to a different artist.
var artistAliases = func() map[string]string {
	m := map[string]string{}
	for _, pair := range [][2]string{
		{"Агата Кристи", "Agatha Christie"},
		{"稲葉曇", "Inabakumori"},
		{"Электрофорез", "Electroforez"},
		{"Дельфин", "Dolphin"},
		{"Пошлая Молли", "Poshlaya Molly"},
		{"Смоки Мо", "Smoky Mo"},
		{"хмыров", "hmyrov"},
		{"Нейромонах Феофан", "Neuromonakh Feofan"},
		{"Александр Рыбак", "Alexander Rybak"},
		{"Остап Парфёнов", "Ostap Parfjonov"},
	} {
		m[normalize(pair[0])] = pair[1]
		m[normalize(pair[1])] = pair[0]
	}
	return m
}()

func ArtistAlias(name string) string { return artistAliases[normalize(name)] }

func aliasMatch(a, b Recording) bool {
	alias := ArtistAlias(a.Artist)
	return alias != "" && normalize(alias) == normalize(b.Artist)
}
