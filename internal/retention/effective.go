package retention

type Effective struct {
	Limits

	Cap       Limits
	CapCustom bool
	Own       Own
	Capped    struct{ Records, Days bool }
}

func stricter(a, b int) int {
	if a == Unlimited {
		return b
	}
	if b == Unlimited {
		return a
	}
	return min(a, b)
}

func wider(own, limit int) bool {
	return limit != Unlimited && own > limit
}

func EffectiveOf(def Limits, exception *Limits, own Own) Effective {
	e := Effective{Cap: def, Own: own}
	if exception != nil {
		e.Cap = *exception
		e.CapCustom = true
	}
	e.Limits = e.Cap
	if own.Records != nil {
		e.Records = stricter(e.Cap.Records, *own.Records)
		e.Capped.Records = wider(*own.Records, e.Cap.Records)
	}
	if own.Days != nil {
		e.Days = stricter(e.Cap.Days, *own.Days)
		e.Capped.Days = wider(*own.Days, e.Cap.Days)
	}
	return e
}
