package api

import (
	"errors"
	"strconv"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/nametext"
	"github.com/robpatriot/nommie/internal/storage"
)

// gameError gives an error from the game service the code the page acts on.
// The engine imports nothing of the API, so its rule errors are named here,
// each kind once. An error that is none of these is returned as it is, and
// is answered as an internal fault.
func gameError(err error) error {
	var rule engine.RuleError
	if errors.As(err, &rule) {
		code, params := ruleCode(rule)
		return apierror.Wrap(err, code, params...)
	}

	var conflict gameservice.VersionConflictError
	var name gameservice.InvalidNameError
	var unknownAI gameservice.UnknownAIError
	var over gameservice.GameOverError
	switch {
	case errors.Is(err, storage.ErrNoGame):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND)
	case errors.Is(err, gameservice.ErrNoVersion):
		return invalid(err, "version")
	case errors.As(err, &conflict):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT,
			"sent", strconv.FormatInt(conflict.Sent, 10),
			"current", strconv.FormatInt(conflict.Current, 10))
	case errors.As(err, &name):
		return invalid(err, "name")
	case errors.Is(err, nametext.ErrHidden):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NAME_HIDDEN_CHARACTER)
	case errors.Is(err, nametext.ErrStacked):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NAME_STACKED_MARKS)
	case errors.As(err, &unknownAI):
		// A label the AI package does not know is the personality's fault;
		// a personality it knows is offered at some difficulties only.
		if _, known := ai.Name(unknownAI.Personality); !known {
			return invalid(err, "personality")
		}
		return invalid(err, "difficulty")
	case errors.As(err, new(gameservice.AINotOfferedError)):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_AI_NOT_OFFERED)
	case errors.As(err, new(gameservice.TooManyGamesError)):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_TOO_MANY_GAMES,
			"limit", strconv.Itoa(gameservice.MaxLiveGames))
	case errors.Is(err, gameservice.ErrLocked):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_GAME_LOCKED)
	case errors.Is(err, gameservice.ErrWrongCode):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_WRONG_JOIN_CODE)
	case errors.Is(err, gameservice.ErrNotHost):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NOT_HOST)
	case errors.As(err, &over):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_GAME_OVER)
	}
	return err
}

// invalid returns the error for a request whose field is at fault.
func invalid(cause error, field string) error {
	return apierror.Wrap(cause, nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, field)
}

// ruleCode returns the code and the parameters of a move the rules refuse.
func ruleCode(rule engine.RuleError) (nommiev1.ErrorCode, []string) {
	switch e := rule.(type) {
	case engine.PhaseMismatchError:
		return nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH, []string{
			"expected", phaseToWire(e.Expected).String(),
			"actual", phaseToWire(e.Actual).String(),
		}
	case engine.OutOfTurnError:
		return nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN, []string{"to_act", seatParam(e.ToAct)}
	case engine.BidNotAllowedError:
		return nommiev1.ErrorCode_ERROR_CODE_BID_NOT_ALLOWED, []string{
			"reason", bidReasonToWire(e.Reason).String(),
			"bid", strconv.Itoa(e.Bid),
			"min", strconv.Itoa(e.Min),
			"max", strconv.Itoa(e.Max),
		}
	case engine.InvalidTrumpError:
		// The API names each trump, and the interceptor refuses a request
		// that names none, so no request can cause this.
		return nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, []string{FieldParam, "trump"}
	case engine.InvalidCardError:
		// As for a trump.
		return nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, []string{FieldParam, "card"}
	case engine.CardNotInHandError:
		return nommiev1.ErrorCode_ERROR_CODE_CARD_NOT_IN_HAND, []string{"card", e.Card.String()}
	case engine.MustFollowSuitError:
		return nommiev1.ErrorCode_ERROR_CODE_MUST_FOLLOW_SUIT, []string{"suit", suitToWire(e.Suit).String()}
	case engine.NotInPregameError:
		return nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, []string{"phase", phaseToWire(e.Phase).String()}
	case engine.GameClosedError:
		// A game is deleted in the transaction that empties it, so a
		// closed one is never there to act on. To the caller it is a game that
		// is gone.
		return nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND, nil
	case engine.GameOverError:
		return nommiev1.ErrorCode_ERROR_CODE_GAME_OVER, nil
	case engine.NoSeatToTakeBackError:
		return nommiev1.ErrorCode_ERROR_CODE_NO_SEAT_TO_TAKE_BACK, nil
	case engine.NotHostError:
		return nommiev1.ErrorCode_ERROR_CODE_NOT_HOST, nil
	case engine.AlreadySeatedError:
		return nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED, []string{"seat", seatParam(e.Seat)}
	case engine.NotSeatedError:
		return nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED, []string{"user_id", strconv.FormatInt(int64(e.Player), 10)}
	case engine.GameFullError:
		return nommiev1.ErrorCode_ERROR_CODE_GAME_FULL, nil
	case engine.FreeSeatAvailableError:
		return nommiev1.ErrorCode_ERROR_CODE_FREE_SEAT_AVAILABLE, nil
	case engine.SeatNotAIError:
		return nommiev1.ErrorCode_ERROR_CODE_SEAT_NOT_AI, []string{"seat", seatParam(e.Seat)}
	case engine.CannotRemoveSelfError:
		return nommiev1.ErrorCode_ERROR_CODE_CANNOT_REMOVE_SELF, nil
	case engine.CannotStartError:
		return nommiev1.ErrorCode_ERROR_CODE_CANNOT_START, nil
	}
	return nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil
}

// seatParam returns a seat as a parameter holds it: its number, from 1.
func seatParam(seat engine.Seat) string {
	return strconv.Itoa(int(seatToWire(seat)))
}
