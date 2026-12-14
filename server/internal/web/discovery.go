package web

import (
	"encoding/json"
	"net/http"

	"meshdeck/internal/core"
)

// discovery is everything the Discovery page needs: presets, beacons, the scan in progress and history.
func (s *Server) discovery(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"presets": d.DiscoveryPresets(),
		"beacons": d.Beacons(),
		"active":  d.ActiveDiscovery(),
		"history": d.DiscoveryHistory(),
	}, nil
}

func (s *Server) startDiscovery(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in core.DiscoveryInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return d.StartDiscovery(in)
}

func (s *Server) cancelDiscovery(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return nil, d.CancelDiscovery()
}

func (s *Server) discoverySession(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	raw, err := d.Discovery(r.PathValue("sid"))
	if err != nil {
		return nil, httpError{http.StatusNotFound, "no such scan"}
	}
	return json.RawMessage(raw), nil
}

func (s *Server) deleteDiscovery(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return nil, d.DeleteDiscovery(r.PathValue("sid"))
}

func (s *Server) applyDiscovery(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Key string `json:"key"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.ApplyDiscovery(r.PathValue("sid"), in.Key)
}

func (s *Server) joinBeacon(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	slot, err := d.JoinBeacon(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	return map[string]int{"slot": slot}, nil
}

func (s *Server) forgetBeacon(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return nil, d.ForgetBeacon(r.PathValue("key"))
}
