package store

import "testing"

func resetReducers(t *testing.T) {
	t.Helper()
	reducers.mu.Lock()
	saved := reducers.list
	reducers.list = nil
	reducers.mu.Unlock()
	t.Cleanup(func() { reducers.mu.Lock(); reducers.list = saved; reducers.mu.Unlock() })
}

func TestRegisterReducerOrderAndEffects(t *testing.T) {
	resetReducers(t)
	var order []string
	mk := func(n string) ReducerFunc {
		return func(s State, _ Msg) (State, []Effect) {
			order = append(order, n)
			return s, []Effect{NewEffect(EffLoadQuestions)}
		}
	}
	RegisterReducerPriority(2, "a", mk("a"))
	RegisterReducer("z", mk("z"))
	RegisterReducer("b", mk("b"))
	_, effs := Reduce(NewState(), ConnChanged{State: ConnConnected})
	if got := order[0] + order[1] + order[2]; got != "bza" {
		t.Fatalf("order %q", got)
	}
	if len(effs) != 3 {
		t.Fatalf("effects %d", len(effs))
	}
}

func TestRegisterReducerPanics(t *testing.T) {
	resetReducers(t)
	f := func(s State, _ Msg) (State, []Effect) { return s, nil }
	RegisterReducer("x", f)
	for name, fn := range map[string]func(){
		"dup":  func() { RegisterReducer("x", f) },
		"nil":  func() { RegisterReducer("y", nil) },
		"name": func() { RegisterReducer("", f) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected a panic", name)
				}
			}()
			fn()
		}()
	}
}

func TestNoReducerLeavesBaseResult(t *testing.T) {
	resetReducers(t)
	s, effs := Reduce(NewState(), ServerConnected{})
	if s.Conn != ConnConnected || len(effs) != 2 {
		t.Fatalf("base result changed: %v %d", s.Conn, len(effs))
	}
}
