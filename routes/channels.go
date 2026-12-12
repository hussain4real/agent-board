package routes

import (
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/models"
)

func Channels(channel *routing.Channels) {
	channel.Private("channels.{channel}", func(r *web.Request, user *models.User) (bool, error) {
		id, err := strconv.ParseInt(r.PathValue("channel"), 10, 64)
		if user == nil || err != nil || id <= 0 {
			return false, nil
		}
		return channelAccess(r, user, id)
	})
	channel.Private("threads.{thread}", func(r *web.Request, user *models.User) (bool, error) {
		id, err := strconv.ParseInt(r.PathValue("thread"), 10, 64)
		if user == nil || err != nil || id <= 0 {
			return false, nil
		}
		thread, err := model.Find[models.Thread](r, id)
		if db.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return channelAccess(r, user, thread.ChannelID)
	})
	channel.Private("identities.{identity}", func(r *web.Request, user *models.User) (bool, error) {
		id, err := strconv.ParseInt(r.PathValue("identity"), 10, 64)
		if user == nil || err != nil || id <= 0 {
			return false, nil
		}
		identity, err := model.Find[models.Identity](r, id)
		if db.IsNotFound(err) {
			return false, nil
		}
		return err == nil && !identity.IsArchived && identity.CanManageToken(user), err
	})
}

func channelAccess(r *web.Request, user *models.User, id int64) (bool, error) {
	ok, err := models.CanUserAccessChannelID(r, id, &user.ID)
	if db.IsNotFound(err) {
		return false, nil
	}
	return ok, err
}
