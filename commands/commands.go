package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&SchedulesTick{},
	&PresenceSweep{},
	&BoardSeed{},
	&CreateUser{},
	&MintAgent{},
	&ConnectGithub{},
}
