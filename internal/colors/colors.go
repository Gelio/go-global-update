package colors

import "github.com/fatih/color"

type DecoratorFactory struct {
	// forceColors forces printing colors in the output even if the standard
	// output is not a TTY.
	forceColors bool
	// disabled turns colors off, whatever the terminal and NO_COLOR say.
	disabled bool
}

func NewFactory(forceColors bool) DecoratorFactory {
	return DecoratorFactory{
		forceColors: forceColors,
	}
}

// NewDisabledFactory returns a factory whose decorators never add colors.
func NewDisabledFactory() DecoratorFactory {
	return DecoratorFactory{disabled: true}
}

// NewDecorator returns a Sprintf-like function that applies the attributes to
// the formatted string.
func (f *DecoratorFactory) NewDecorator(attributes ...color.Attribute) func(a ...interface{}) string {
	c := color.New(attributes...)
	switch {
	case f.disabled:
		c.DisableColor()
	case f.forceColors:
		c.EnableColor()
	}

	return c.Sprint
}
