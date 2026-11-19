package model

type ID int

type Detail[T any] struct {
	Value T
}
