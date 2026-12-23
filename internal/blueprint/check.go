package blueprint

import "context"

func (s *Service) CheckGraph(ctx context.Context, groupID int64, g Graph) (Validation, error) {
	gs, kvOff, err := s.groupState(ctx, groupID)
	if err != nil {
		return Validation{}, err
	}
	g, upgraded := normalize(g)
	v, err := ValidateGraph(ctx, g, groupID, s.checker(), gs, kvOff)
	if err != nil {
		return Validation{}, err
	}
	if upgraded {
		v.Graph = &g
	}
	return v, nil
}
