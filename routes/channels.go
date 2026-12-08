package routes

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/models"
)

func Channels(channel *routing.Channels) {
	channel.Private("board", func(_ *web.Request, user *models.User) (bool, error) {
		return user != nil, nil
	})
	channel.Private("threads.{thread}", func(_ *web.Request, user *models.User) (bool, error) {
		return user != nil, nil
	})
	channel.Private("identities.{identity}", func(_ *web.Request, user *models.User) (bool, error) {
		return user != nil, nil
	})
}
