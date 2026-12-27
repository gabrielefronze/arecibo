package identity

import (
	"context"
	"strings"
	"unicode"

	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
	"github.com/nyaruka/phonenumbers"
)

const nameSimilarityThreshold = 0.92

type Resolver struct {
	Store         *store.Store
	DefaultRegion string
}

func New(s *store.Store, defaultRegion string) *Resolver {
	if defaultRegion == "" {
		defaultRegion = "US"
	}
	return &Resolver{Store: s, DefaultRegion: defaultRegion}
}

// NormalizePhone returns E.164 or empty if unparseable.
func (r *Resolver) NormalizePhone(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	num, err := phonenumbers.Parse(raw, r.DefaultRegion)
	if err == nil {
		// Prefer valid numbers; still format possible numbers for sandbox accounts.
		if phonenumbers.IsValidNumber(num) || phonenumbers.IsPossibleNumber(num) {
			return phonenumbers.Format(num, phonenumbers.E164)
		}
	}
	// Accept already-looking E.164 / digit strings without strict validity.
	digits := strings.Builder{}
	for i, ch := range raw {
		if unicode.IsDigit(ch) {
			digits.WriteRune(ch)
		} else if !(i == 0 && ch == '+') && ch != ' ' && ch != '-' && ch != '(' && ch != ')' {
			continue
		}
	}
	d := digits.String()
	if len(d) >= 10 {
		if strings.HasPrefix(raw, "+") || len(d) > 10 {
			return "+" + d
		}
		// Assume default region country calling code for national numbers is not
		// applied here; re-parse via library with region.
		if n2, err := phonenumbers.Parse(d, r.DefaultRegion); err == nil {
			return phonenumbers.Format(n2, phonenumbers.E164)
		}
	}
	return ""
}

// ResolveContact upserts the remote contact and links it to a person.
// Returns the person id and whether a new person was created.
func (r *Resolver) ResolveContact(ctx context.Context, c store.RemoteContact) (personID string, createdPerson bool, err error) {
	if c.PhoneE164 != nil && *c.PhoneE164 != "" {
		normalized := r.NormalizePhone(*c.PhoneE164)
		if normalized != "" {
			c.PhoneE164 = &normalized
		} else {
			c.PhoneE164 = nil
		}
	}

	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if strings.Contains(c.MetaJSON, `"kind":"group"`) {
		c.PhoneE164 = nil
	}

	upserted, isNew, err := r.Store.UpsertRemoteContact(ctx, c)
	if err != nil {
		return "", false, err
	}
	c = upserted

	// Already linked? The contact may have just gained a name or phone (e.g. it
	// was first seen as a bare message sender), so refresh and re-match.
	if !isNew {
		if p, err := r.Store.GetPersonForRemoteContact(ctx, c.ID); err == nil {
			if p.DisplayName == c.RemoteID {
				if name := pickDisplayName(c); name != p.DisplayName {
					p.DisplayName = name
					if err := r.Store.UpdatePerson(ctx, p); err != nil {
						return "", false, err
					}
				}
			}
			if target, err := r.mergeByPhone(ctx, c, p.ID); err != nil {
				return "", false, err
			} else if target != "" {
				return target, false, nil
			}
			if !strings.Contains(c.MetaJSON, `"kind":"group"`) {
				_ = r.suggestMerges(ctx, p)
				_ = r.suggestUsernameMerges(ctx, c, p.ID)
			}
			return p.ID, false, nil
		}
	}

	// Auto-merge by phone.
	if c.PhoneE164 != nil && *c.PhoneE164 != "" {
		matches, err := r.Store.FindRemoteContactsByPhone(ctx, *c.PhoneE164)
		if err != nil {
			return "", false, err
		}
		for _, m := range matches {
			if m.ID == c.ID {
				continue
			}
			p, err := r.Store.GetPersonForRemoteContact(ctx, m.ID)
			if err != nil {
				continue
			}
			if err := r.Store.LinkIdentity(ctx, p.ID, c.ID, "auto"); err != nil {
				return "", false, err
			}
			return p.ID, false, nil
		}
	}

	// Create new person.
	person := store.Person{
		ID:          uuid.NewString(),
		DisplayName: pickDisplayName(c),
	}
	if err := r.Store.CreatePerson(ctx, person); err != nil {
		return "", false, err
	}
	if err := r.Store.LinkIdentity(ctx, person.ID, c.ID, "auto"); err != nil {
		return "", false, err
	}

	if !strings.Contains(c.MetaJSON, `"kind":"group"`) {
		_ = r.suggestMerges(ctx, person)
		_ = r.suggestUsernameMerges(ctx, c, person.ID)
	}
	return person.ID, true, nil
}

// mergeByPhone folds personID into another person that owns a contact with the
// same phone, unless the user split them apart. Returns the surviving person
// id, or "" if nothing was merged.
func (r *Resolver) mergeByPhone(ctx context.Context, c store.RemoteContact, personID string) (string, error) {
	if c.PhoneE164 == nil || *c.PhoneE164 == "" {
		return "", nil
	}
	matches, err := r.Store.FindRemoteContactsByPhone(ctx, *c.PhoneE164)
	if err != nil {
		return "", err
	}
	for _, m := range matches {
		if m.ID == c.ID {
			continue
		}
		other, err := r.Store.GetPersonForRemoteContact(ctx, m.ID)
		if err != nil || other.ID == personID {
			continue
		}
		if blocked, err := r.Store.IsMergeBlocked(ctx, personID, other.ID); err != nil || blocked {
			continue
		}
		if err := r.Store.MergePersons(ctx, other.ID, personID); err != nil {
			return "", err
		}
		return other.ID, nil
	}
	return "", nil
}

func pickDisplayName(c store.RemoteContact) string {
	if c.DisplayName != "" {
		return c.DisplayName
	}
	if c.Username != nil && *c.Username != "" {
		return *c.Username
	}
	if c.PhoneE164 != nil {
		return *c.PhoneE164
	}
	return c.RemoteID
}

func (r *Resolver) suggestUsernameMerges(ctx context.Context, c store.RemoteContact, personID string) error {
	if c.Username == nil || strings.TrimSpace(*c.Username) == "" {
		return nil
	}
	matches, err := r.Store.FindRemoteContactsByUsername(ctx, strings.TrimSpace(*c.Username))
	if err != nil {
		return err
	}
	for _, m := range matches {
		if m.ID == c.ID {
			continue
		}
		other, err := r.Store.GetPersonForRemoteContact(ctx, m.ID)
		if err != nil || other.ID == personID {
			continue
		}
		blocked, err := r.Store.IsMergeBlocked(ctx, personID, other.ID)
		if err != nil || blocked {
			continue
		}
		_ = r.Store.UpsertMergeSuggestion(ctx, store.MergeSuggestion{
			ID:        uuid.NewString(),
			PersonAID: personID,
			PersonBID: other.ID,
			Reason:    "same_username",
			Score:     1,
		})
	}
	return nil
}

func (r *Resolver) suggestMerges(ctx context.Context, person store.Person) error {
	others, err := r.Store.ListPersonsForNameMatch(ctx, person.ID)
	if err != nil {
		return err
	}
	norm := normalizeName(person.DisplayName)
	if norm == "" {
		return nil
	}
	for _, other := range others {
		blocked, err := r.Store.IsMergeBlocked(ctx, person.ID, other.ID)
		if err != nil || blocked {
			continue
		}
		score := jaroWinkler(norm, normalizeName(other.DisplayName))
		if score < nameSimilarityThreshold {
			continue
		}
		_ = r.Store.UpsertMergeSuggestion(ctx, store.MergeSuggestion{
			ID:        uuid.NewString(),
			PersonAID: person.ID,
			PersonBID: other.ID,
			Reason:    "similar_name",
			Score:     score,
		})
	}
	return nil
}

func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// jaroWinkler implements a simple Jaro-Winkler similarity in [0,1].
func jaroWinkler(s1, s2 string) float64 {
	if s1 == s2 {
		return 1
	}
	if s1 == "" || s2 == "" {
		return 0
	}
	jaro := jaro(s1, s2)
	prefix := 0
	maxPrefix := 4
	for prefix < maxPrefix && prefix < len(s1) && prefix < len(s2) && s1[prefix] == s2[prefix] {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}

func jaro(s1, s2 string) float64 {
	r1 := []rune(s1)
	r2 := []rune(s2)
	if len(r1) == 0 || len(r2) == 0 {
		return 0
	}
	matchDist := max(len(r1), len(r2))/2 - 1
	if matchDist < 0 {
		matchDist = 0
	}
	s1Matches := make([]bool, len(r1))
	s2Matches := make([]bool, len(r2))
	matches := 0
	transpositions := 0

	for i := range r1 {
		start := max(0, i-matchDist)
		end := min(i+matchDist+1, len(r2))
		for j := start; j < end; j++ {
			if s2Matches[j] || r1[i] != r2[j] {
				continue
			}
			s1Matches[i] = true
			s2Matches[j] = true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0
	}
	k := 0
	for i := range r1 {
		if !s1Matches[i] {
			continue
		}
		for !s2Matches[k] {
			k++
		}
		if r1[i] != r2[k] {
			transpositions++
		}
		k++
	}
	m := float64(matches)
	return (m/float64(len(r1)) + m/float64(len(r2)) + (m-float64(transpositions)/2)/m) / 3
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
