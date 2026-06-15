package api

import (
	"fmt"
	"strconv"
	"strings"
)

type numericExpressionParser struct {
	tokens []string
	pos    int
	values map[string]float64
}

func evalNumericExpression(expression string, values map[string]float64) (float64, error) {
	if value, ok, err := evalNumericFunctionExpression(strings.TrimSpace(expression), values); ok || err != nil {
		return value, err
	}
	parser := numericExpressionParser{tokens: tokenizeNumericExpression(expression), values: values}
	if len(parser.tokens) == 0 {
		return 0, fmt.Errorf("empty expression")
	}
	value, err := parser.parseExpression()
	if err != nil {
		return 0, err
	}
	if parser.pos < len(parser.tokens) {
		return 0, fmt.Errorf("unexpected token %s", parser.tokens[parser.pos])
	}
	return value, nil
}

func evalNumericFunctionExpression(expression string, values map[string]float64) (float64, bool, error) {
	open := strings.Index(expression, "(")
	if open <= 0 || !strings.HasSuffix(expression, ")") {
		return 0, false, nil
	}
	name := strings.TrimSpace(expression[:open])
	args := splitFunctionArgs(expression[open+1 : len(expression)-1])
	if len(args) == 0 {
		return 0, true, fmt.Errorf("empty function arguments")
	}
	argValues := make([]float64, 0, len(args))
	for _, arg := range args {
		value, err := evalNumericExpression(arg, values)
		if err != nil {
			if name == "fallback" {
				continue
			}
			return 0, true, err
		}
		argValues = append(argValues, value)
	}
	if len(argValues) == 0 {
		return 0, true, fmt.Errorf("no usable function arguments")
	}
	value, err := applyNumericFunction(name, argValues)
	if err != nil {
		return 0, false, nil
	}
	return value, true, nil
}

func applyNumericFunction(name string, values []float64) (float64, error) {
	if len(values) == 0 {
		return 0, fmt.Errorf("no usable function arguments")
	}
	switch strings.TrimSpace(name) {
	case "fallback", "coalesce", "first":
		return values[0], nil
	case "sum":
		var total float64
		for _, value := range values {
			total += value
		}
		return total, nil
	case "avg", "mean":
		var total float64
		for _, value := range values {
			total += value
		}
		return total / float64(len(values)), nil
	case "min":
		return aggregateFloatValues(values, "min"), nil
	case "max":
		return aggregateFloatValues(values, "max"), nil
	case "count":
		return float64(len(values)), nil
	default:
		return 0, fmt.Errorf("unknown function %s", name)
	}
}

func splitFunctionArgs(raw string) []string {
	args := []string{}
	depth := 0
	start := 0
	for index, ch := range raw {
		switch ch {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				if value := strings.TrimSpace(raw[start:index]); value != "" {
					args = append(args, value)
				}
				start = index + 1
			}
		}
	}
	if value := strings.TrimSpace(raw[start:]); value != "" {
		args = append(args, value)
	}
	return args
}

func tokenizeNumericExpression(expression string) []string {
	tokens := []string{}
	for index := 0; index < len(expression); {
		ch := expression[index]
		if ch == ' ' || ch == '\t' || ch == '\n' {
			index++
			continue
		}
		if strings.ContainsRune("+-*/(),", rune(ch)) {
			tokens = append(tokens, string(ch))
			index++
			continue
		}
		start := index
		for index < len(expression) {
			next := expression[index]
			if next == ' ' || next == '\t' || next == '\n' || strings.ContainsRune("+-*/(),", rune(next)) {
				break
			}
			index++
		}
		tokens = append(tokens, expression[start:index])
	}
	return tokens
}

func (parser *numericExpressionParser) parseExpression() (float64, error) {
	value, err := parser.parseTerm()
	if err != nil {
		return 0, err
	}
	for parser.match("+") || parser.match("-") {
		operator := parser.tokens[parser.pos-1]
		right, err := parser.parseTerm()
		if err != nil {
			return 0, err
		}
		if operator == "+" {
			value += right
		} else {
			value -= right
		}
	}
	return value, nil
}

func (parser *numericExpressionParser) parseTerm() (float64, error) {
	value, err := parser.parseFactor()
	if err != nil {
		return 0, err
	}
	for parser.match("*") || parser.match("/") {
		operator := parser.tokens[parser.pos-1]
		right, err := parser.parseFactor()
		if err != nil {
			return 0, err
		}
		if operator == "*" {
			value *= right
		} else {
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			value /= right
		}
	}
	return value, nil
}

func (parser *numericExpressionParser) parseFactor() (float64, error) {
	if parser.match("-") {
		value, err := parser.parseFactor()
		return -value, err
	}
	if parser.match("(") {
		value, err := parser.parseExpression()
		if err != nil {
			return 0, err
		}
		if !parser.match(")") {
			return 0, fmt.Errorf("missing closing parenthesis")
		}
		return value, nil
	}
	if parser.pos >= len(parser.tokens) {
		return 0, fmt.Errorf("unexpected end")
	}
	token := parser.tokens[parser.pos]
	parser.pos++
	if value, err := strconv.ParseFloat(token, 64); err == nil {
		return value, nil
	}
	if parser.match("(") {
		values := []float64{}
		if parser.match(")") {
			return 0, fmt.Errorf("empty function arguments")
		}
		for {
			value, err := parser.parseExpression()
			if err != nil {
				if token == "fallback" || token == "coalesce" {
					for parser.pos < len(parser.tokens) && parser.tokens[parser.pos] != "," && parser.tokens[parser.pos] != ")" {
						parser.pos++
					}
				} else {
					return 0, err
				}
			} else {
				values = append(values, value)
			}
			if parser.match(")") {
				break
			}
			if !parser.match(",") {
				return 0, fmt.Errorf("missing function argument separator")
			}
		}
		return applyNumericFunction(token, values)
	}
	if value, ok := parser.values[token]; ok {
		return value, nil
	}
	return 0, fmt.Errorf("unknown variable %s", token)
}

func (parser *numericExpressionParser) match(token string) bool {
	if parser.pos >= len(parser.tokens) || parser.tokens[parser.pos] != token {
		return false
	}
	parser.pos++
	return true
}
