package userroute

import "strings"

type Atom struct {
	Key   string
	Value string
}

type Group struct {
	Landing    string
	Attributes []Atom
}

func IsTyped(expression string) bool {
	return strings.HasPrefix(expression, "landing:") || strings.HasPrefix(expression, "attr:")
}

func ParseGroup(expression string) (Group, error) {
	var group Group
	if len(expression) > MaxAlternativeBytes {
		return group, LimitExceeded.Err()
	}
	var previous Atom
	atoms := 0
	for rest := expression; ; {
		atom, tail, more := strings.Cut(rest, ";")
		atoms++
		if atoms > MaxAtoms {
			return Group{}, LimitExceeded.Err()
		}
		switch {
		case strings.HasPrefix(atom, "landing:"):
			if atoms != 1 {
				return Group{}, Noncanonical.Err()
			}
			landing := atom[len("landing:"):]
			if status := token(landing, MaxLandingBytes, true); status != Valid {
				return Group{}, status.Err()
			}
			group.Landing = landing
		case strings.HasPrefix(atom, "attr:"):
			key, value, found := strings.Cut(atom[len("attr:"):], "=")
			if !found {
				return Group{}, InvalidSyntax.Err()
			}
			if status := token(key, MaxKeyBytes, false); status != Valid {
				return Group{}, status.Err()
			}
			if status := token(value, MaxValueBytes, true); status != Valid {
				return Group{}, status.Err()
			}
			if len(group.Attributes) > 0 {
				order := compareTokens(key, previous.Key, true)
				if order < 0 || order == 0 && compareTokens(value, previous.Value, false) <= 0 {
					return Group{}, Noncanonical.Err()
				}
			}
			previous = Atom{key, value}
			group.Attributes = append(group.Attributes, previous)
		default:
			return Group{}, InvalidSyntax.Err()
		}
		if !more {
			return group, nil
		}
		rest = tail
	}
}

func (g *Group) Match(view *View) bool {
	hookGroup()
	if view.status != Plain && view.status != Valid {
		return false
	}
	if g.Landing != "" && g.Landing != view.Landing() {
		return false
	}
	for _, atom := range g.Attributes {
		hookPredicate()
		if !view.Has(atom.Key, atom.Value) {
			return false
		}
	}
	return true
}
