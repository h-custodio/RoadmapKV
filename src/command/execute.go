package command

import (
	"RoadmapKV/src/storage"
	"strings"
)

type Mutation struct {
	Command string // "SET" or "DEL"
	Key     string
	Value   []byte // used by SET
}

type CmdResult struct {
	Response  []byte
	Mutation  *Mutation // nil when no successful mutation should be persisted
	CloseConn bool
}

func Execute(s *storage.Store, args [][]byte) CmdResult {
	if len(args) == 0 {
		return CmdResult{
			Response: []byte("empty command"),
		}
	}

	command := strings.ToUpper(string(args[0]))

	switch command {
	case "SET":
		return set(s, args)

	case "GET":
		return get(s, args)

	case "DEL":
		return del(s, args)

	case "PING":
		return CmdResult{
			Response: []byte("PONG"),
		}

	case "QUIT":
		return quit()

	default:
		return CmdResult{
			Response: []byte("command unknown"),
		}
	}
}

func set(s *storage.Store, args [][]byte) CmdResult {
	if len(args) != 3 {
		return CmdResult{
			Response: []byte("not valid"),
		}
	}

	// args[0] is set, args[1] is key, args[2] is value
	s.Set(string(args[1]), args[2])
	return CmdResult{
		Response: []byte("OK"),
		Mutation: &Mutation{
			Command: "SET",
			Key:     string(args[1]),
			Value:   append([]byte(nil), args[2]...),
		},
	}
}

func get(s *storage.Store, args [][]byte) CmdResult {
	if len(args) != 2 {
		return CmdResult{
			Response: []byte("not valid"),
		}
	}

	key := args[1]
	value := s.Get(string(key))

	if value == nil {
		return CmdResult{
			Response: []byte("not valid"),
		}
	}

	return CmdResult{
		Response: value,
	}
}

func del(s *storage.Store, args [][]byte) CmdResult {
	if len(args) != 2 {
		return CmdResult{
			Response: []byte("not valid"),
		}
	}

	key := args[1]
	success := s.Delete(string(key))

	if !success {
		return CmdResult{
			Response: []byte("not valid"),
		}
	}

	return CmdResult{
		Response: []byte("OK"),
		Mutation: &Mutation{
			Command: "DEL",
			Key:     string(args[1]),
		},
	}
}

func quit() CmdResult {
	return CmdResult{
		Response:  []byte("Quitting..."),
		CloseConn: true,
	}
}
