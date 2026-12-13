package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&SchedulesTick{},
	&PresenceSweep{},
	&DrainWakes{},
	&BoardSeed{},
	&CreateUser{},
	&MintAgent{},
	&ConnectGithub{},
}
