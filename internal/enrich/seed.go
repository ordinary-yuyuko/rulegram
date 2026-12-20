package enrich

type Seed struct {
	Bios map[int64]string
}

func (x *Session) Seed(seed Seed) { x.seed = seed }
