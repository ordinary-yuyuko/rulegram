package enrich

type Seed struct {
	Bios   map[int64]string
	Images map[string][]ImageResult
}

func (x *Session) Seed(seed Seed) { x.seed = seed }
