package route

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"unicode"

	"github.com/ettle/strcase"
)

type providerSegment struct {
	literal   string
	input     int
	remainder bool
}

type pathParameter struct {
	name string
	typ  types.Type
}

func providerPath(doc string, params *types.Tuple) ([]providerSegment, error) {
	var segments []providerSegment
	used := make(map[int]bool)
	for _, line := range strings.Split(doc, "\n") {
		value, found := strings.CutPrefix(line, "Path:")
		if !found {
			continue
		}
		if segments != nil {
			return nil, fmt.Errorf("multiple GoDoc Path directives")
		}
		parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(value), "/"), "/")
		for index, part := range parts {
			if part == "" || strings.ContainsFunc(part, unicode.IsSpace) {
				return nil, fmt.Errorf("invalid segment %q in GoDoc Path", part)
			}
			segment := providerSegment{literal: part, input: -1}
			if part != "{argname}" && strings.ContainsAny(part, "{}") {
				name := strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")
				if part != "{"+name+"}" {
					return nil, fmt.Errorf("invalid placeholder %q in GoDoc Path", part)
				}
				name, segment.remainder = strings.CutSuffix(name, "...")
				if !token.IsIdentifier(name) || name == "_" {
					return nil, fmt.Errorf("invalid placeholder %q in GoDoc Path", part)
				}
				var expected types.Type = stringType
				if segment.remainder {
					if index != len(parts)-1 {
						return nil, fmt.Errorf("GoDoc Path remainder %q must be the final segment", part)
					}
					expected = types.NewSlice(stringType)
				}
				for i := 0; i < params.Len(); i++ {
					if param := params.At(i); param.Name() == name && types.Identical(param.Type(), expected) {
						segment.input = i
						break
					}
				}
				if segment.input < 0 {
					return nil, fmt.Errorf("GoDoc Path placeholder %q requires a %s parameter named %s", part, expected, name)
				}
				if used[segment.input] {
					return nil, fmt.Errorf("duplicate GoDoc Path placeholder %q", part)
				}
				used[segment.input] = true
			}
			segments = append(segments, segment)
		}
	}
	return segments, nil
}

func (handler *handlerPlan) addProviderPath(arg *argumentPlan) error {
	getter := arg.getter
	segments := getter.segments
	if segments == nil {
		switch getter.path {
		case noPath:
			return nil
		case fixedPath:
			segments = []providerSegment{{literal: getter.name, input: -1}}
		case namedFixedPath, variablePath:
			segments = []providerSegment{{literal: "{argname}", input: -1}}
			if getter.path == variablePath {
				segments = append(segments, providerSegment{input: slices.Index(getter.inputs, bindPathValue)})
			}
		}
	}
	if handler.remainder != "" {
		return fmt.Errorf("cannot add a path segment after the remaining path")
	}
	argumentName := strcase.ToKebab(arg.name)
	for _, segment := range segments {
		if segment.input < 0 {
			literal := segment.literal
			if literal == "{argname}" {
				literal = argumentName
			}
			if literal == "" {
				return fmt.Errorf("empty fixed path segment")
			}
			handler.path = append(handler.path, strings.ToLower(literal))
			continue
		}
		if segment.remainder {
			input := getter.fn.Type().(*types.Signature).Params().At(segment.input)
			handler.remainder = argumentName + "-" + strcase.ToKebab(input.Name())
			continue
		}
		if arg.variables == nil {
			arg.variables = make(map[int]int)
		}
		arg.variables[segment.input] = len(handler.pathParams)
		parameter := pathParameter{name: arg.name, typ: arg.typ}
		if getter.segments != nil {
			input := getter.fn.Type().(*types.Signature).Params().At(segment.input)
			parameter.name = argumentName + "-" + strcase.ToKebab(input.Name())
			parameter.typ = stringType
		}
		handler.pathParams = append(handler.pathParams, parameter)
		handler.path = append(handler.path, "")
	}
	if len(arg.variables) == 1 && handler.remainder == "" {
		handler.pathParams[len(handler.pathParams)-1].typ = arg.typ
	}
	return nil
}
