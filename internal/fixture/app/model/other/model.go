package model

type ID int

type Address struct {
	City    string `json:"city"`
	Country string `json:"country"`
}

type Detail[T any] struct {
	Value T
}
