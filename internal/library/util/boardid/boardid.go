// Package boardid converts a journey board's serial to its public id and back.
package boardid

import (
	"math"

	"github.com/pkg/errors"
	"github.com/sqids/sqids-go"
)

const (
	minAlphabetLength = 3
	minIDLength       = 8
	maxIDLength       = 16 // mdl_mst_journey_board.public_id is varchar(16)

	alphabetErrPrefix = "invalid data.journey_board.sqids_alphabet in files/etc/configuration/medilink.<ENVIRONMENT>.json"
)

type Encoder struct {
	sqids *sqids.Sqids
}

// New returns an encoder for the alphabet. Its errors never include the alphabet or any part of it.
func New(alphabet string) (*Encoder, error) {
	if err := validateAlphabet(alphabet); err != nil {
		return nil, errors.Wrap(err, alphabetErrPrefix)
	}
	// A nil Blocklist keeps the library's default profanity blocklist on; an empty slice would turn it off.
	s, err := sqids.New(sqids.Options{Alphabet: alphabet, MinLength: minIDLength})
	if err != nil {
		return nil, errors.Wrap(err, alphabetErrPrefix)
	}
	return &Encoder{sqids: s}, nil
}

// validateAlphabet is stricter than the library, which replaces an empty alphabet
// with its public default and accepts characters that are unsafe in a URL.
func validateAlphabet(alphabet string) error {
	if alphabet == "" {
		return errors.New("alphabet is empty")
	}
	seen := map[rune]bool{}
	repeated := false
	for _, c := range alphabet {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return errors.New("alphabet must contain only ASCII letters and digits")
		}
		repeated = repeated || seen[c]
		seen[c] = true
	}
	if len(alphabet) < minAlphabetLength {
		return errors.Errorf("alphabet must have at least %d characters", minAlphabetLength)
	}
	if repeated {
		return errors.New("alphabet must not repeat characters")
	}
	return nil
}

// Encode returns the public id of a positive serial.
func (e *Encoder) Encode(serial int64) (string, error) {
	if serial <= 0 {
		return "", errors.Errorf("board serial %d is not positive", serial)
	}
	id, err := e.sqids.Encode([]uint64{uint64(serial)})
	if err != nil {
		return "", errors.Wrapf(err, "encode board serial %d", serial)
	}
	if len(id) > maxIDLength {
		return "", errors.Errorf("public id of board serial %d is longer than %d characters", serial, maxIDLength)
	}
	if numbers := e.sqids.Decode(id); len(numbers) != 1 || numbers[0] != uint64(serial) {
		return "", errors.Errorf("public id of board serial %d does not decode back to it", serial)
	}
	return id, nil
}

// Decode returns the serial of an id that Encode produced with the same alphabet.
func (e *Encoder) Decode(id string) (int64, error) {
	numbers := e.sqids.Decode(id)
	if len(numbers) != 1 || numbers[0] > math.MaxInt64 {
		return 0, errors.New("invalid board public id")
	}
	// Several strings can decode to one serial; only the encoded one is valid.
	serial := int64(numbers[0])
	if canonical, err := e.Encode(serial); err != nil || canonical != id {
		return 0, errors.New("invalid board public id")
	}
	return serial, nil
}
