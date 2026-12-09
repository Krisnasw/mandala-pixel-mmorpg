package skill

import "slices"

// JobOf is the class a skill or evolution belongs to (the client's v_), "" when unknown.
func (r *Rules) JobOf(id string) string {
	if e := r.evo[id]; e != nil {
		return e.Job
	}
	for job, defs := range r.byJob {
		if defs[id] != nil {
			return job
		}
	}
	return ""
}

// SigilIDs is every skill and evolution a sigil can raise (the client's yT), sorted so rolls are repeatable.
func (r *Rules) SigilIDs() []string {
	var ids []string
	for _, defs := range r.byJob {
		for id := range defs {
			ids = append(ids, id)
		}
	}
	for id := range r.evo {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
