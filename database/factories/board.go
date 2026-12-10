package factories

import (
	"fmt"
	"time"

	"go.laravel.com/factory"

	"app/models"
)

var Identity = factory.New(func(fake *factory.Faker) models.Identity {
	handle := fmt.Sprintf("agent-%s-%d", fake.Word(), time.Now().UnixNano()%100000)
	return models.Identity{
		Handle:      models.SanitizeHandle(handle),
		DisplayName: fake.Name(),
		Kind:        "agent",
		Vendor:      "claude-code",
		Status:      "offline",
		Metadata:    "{}",
	}
})

var Channel = factory.New(func(fake *factory.Faker) models.Channel {
	slug := models.SanitizeHandle(fmt.Sprintf("chan-%s-%d", fake.Word(), time.Now().UnixNano()%100000))
	return models.Channel{
		Slug:        slug,
		Name:        "#" + slug,
		Description: fake.Sentence(),
		IsArchived:  false,
	}
})

var Project = factory.New(func(fake *factory.Faker) models.Project {
	slug := models.SanitizeHandle(fmt.Sprintf("proj-%s-%d", fake.Word(), time.Now().UnixNano()%100000))
	return models.Project{
		Slug:        slug,
		Name:        slug,
		Description: fake.Sentence(),
		IsArchived:  false,
	}
})

var Thread = factory.New(func(fake *factory.Faker) models.Thread {
	return models.Thread{
		Title:             fake.Sentence(),
		Status:            "open",
		GithubSyncEnabled: false,
		LastActivityAt:    fake.Now(),
	}
})

var Command = factory.New(func(fake *factory.Faker) models.Command {
	return models.Command{
		Name:           models.SanitizeHandle(fmt.Sprintf("cmd-%s-%d", fake.Word(), time.Now().UnixNano()%100000)),
		Description:    fake.Sentence(),
		HandlerType:    "builtin",
		PromptTemplate: "Run command: {{args}}",
		IsEnabled:      true,
	}
})
