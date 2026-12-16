module example.com/m

go 1.16

require (
	a.io/x v1.0.0
	b.io/y v2.0.0 // indirect
)

replace c.io/z => c.io/z-fork v1.1.0
replace a.io/x v0.9.0 => a.io/x v0.9.1
replace a.io/x v1.0.0 => ./local
exclude d.io/e v1.0.0
