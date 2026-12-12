package listeners

import laravel "go.laravel.com"

var All = []laravel.Listener{
	laravel.Listen(HandleExample),
	laravel.Listen(OnMessagePosted),
	laravel.Listen(OnThreadUpdated),
	laravel.Listen(OnInboxUpdated),
	laravel.Listen(WakeRecipient),
}
