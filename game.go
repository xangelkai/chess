package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"

	"github.com/notnil/chess"
)

var notation chess.UCINotation

type match struct {
	id          uint64
	game        *chess.Game
	color       chess.Color
	level       int
	model       modelSet
	thinking    bool
	engineError string
	cancel      context.CancelFunc
}

type gameState struct {
	ID       uint64   `json:"id"`
	FEN      string   `json:"fen"`
	Color    string   `json:"color"`
	Turn     string   `json:"turn"`
	Level    int      `json:"level"`
	Legal    []string `json:"legal"`
	Moves    []string `json:"moves"`
	Last     string   `json:"last"`
	Result   string   `json:"result"`
	Reason   string   `json:"reason"`
	Check    bool     `json:"check"`
	Claim    bool     `json:"claim"`
	Thinking bool     `json:"thinking"`
	Error    string   `json:"error"`
}

func colorName(color chess.Color) string {
	if color == chess.Black {
		return "black"
	}
	return "white"
}

func (m *match) state() gameState {
	game := m.game
	state := gameState{
		ID: m.id, FEN: game.FEN(), Color: colorName(m.color), Turn: colorName(game.Position().Turn()),
		Level: m.level, Legal: []string{}, Moves: []string{}, Thinking: m.thinking, Error: m.engineError,
	}
	algebraic := chess.AlgebraicNotation{}
	for i, move := range game.Moves() {
		pos := game.Positions()[i]
		san := algebraic.Encode(pos, move)
		state.Moves = append(state.Moves, san)
		state.Last = notation.Encode(pos, move)
	}
	if len(state.Moves) > 0 {
		last := state.Moves[len(state.Moves)-1]
		state.Check = last[len(last)-1] == '+' || last[len(last)-1] == '#'
	}
	if game.Outcome() != chess.NoOutcome {
		state.Result = string(game.Outcome())
		state.Reason = resultReason(game.Method())
	} else if game.Position().Turn() == m.color {
		for _, move := range game.ValidMoves() {
			state.Legal = append(state.Legal, notation.Encode(game.Position(), move))
		}
		state.Claim = m.drawMethod() != chess.NoMethod
	}
	return state
}

func resultReason(method chess.Method) string {
	switch method {
	case chess.Checkmate:
		return "Checkmate"
	case chess.Stalemate:
		return "Stalemate"
	case chess.InsufficientMaterial:
		return "Insufficient material"
	case chess.ThreefoldRepetition, chess.FivefoldRepetition:
		return "Repetition"
	case chess.FiftyMoveRule, chess.SeventyFiveMoveRule:
		return "Move limit"
	default:
		return "Game over"
	}
}

func (m *match) drawMethod() chess.Method {
	for _, method := range m.game.EligibleDraws() {
		if method == chess.ThreefoldRepetition || method == chess.FiftyMoveRule {
			return method
		}
	}
	return chess.NoMethod
}

func (m *match) play(move string) error {
	if m.game.Outcome() != chess.NoOutcome {
		return errors.New("the game has ended")
	}
	if len(move) != 4 && len(move) != 5 {
		return errors.New("invalid move")
	}
	return m.game.MoveStr(move)
}

func (s *server) newGame(color chess.Color, level int) {
	id := uint64(1)
	if s.match != nil {
		id = s.match.id + 1
		if s.match.cancel != nil {
			s.match.cancel()
		}
	}
	s.match = &match{id: id, game: chess.NewGame(chess.UseNotation(notation)), color: color, level: level, model: s.models}
	s.startBot()
}

// The caller holds s.mu. Engine calls never hold the server lock.
func (s *server) startBot() {
	m := s.match
	if m.thinking || m.game.Outcome() != chess.NoOutcome || m.game.Position().Turn() == m.color {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.thinking = true
	m.engineError = ""
	positions := m.game.Positions()
	moves := make([]string, 0, len(positions)-1)
	for i, move := range m.game.Moves() {
		moves = append(moves, notation.Encode(positions[i], move))
	}
	weights := filepath.Join(m.model.dir, weightName(m.level))
	go func() {
		defer cancel()
		move, err := s.engine.move(ctx, weights, moves)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.match != m {
			return
		}
		m.thinking = false
		m.cancel = nil
		if err == nil {
			err = m.play(move)
		}
		if err != nil {
			log.Printf("Maia move failed: %v", err)
			m.engineError = fmt.Sprintf("Maia could not play a move: %v", err)
		}
	}()
}
