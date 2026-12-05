package geoip

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/console"
)

// Update is geoip:update, which updates the selected service's data, such
// as maxmind_database downloading a new database.
type Update struct{ geoip *GeoIP }

// Name returns the command's name.
func (*Update) Name() string { return "geoip:update" }

// Description describes the command.
func (*Update) Description() string {
	return "Update GeoIP database files to the latest version"
}

// Run updates the service's data, or says the service has none to update.
func (c *Update) Run(ctx context.Context, out *console.Console) error {
	service, err := c.geoip.Service()
	if err != nil {
		return err
	}
	updater, ok := service.(Updater)
	if !ok {
		out.Infof("The current service %q does not support updating.", c.geoip.Config().Service)

		return nil
	}

	out.Info("Updating...")
	message, err := updater.Update(ctx)
	if err != nil {
		return fmt.Errorf("update failed: %w", err)
	}
	out.Success(message)

	return nil
}

// Clear is geoip:clear, which clears the cached locations.
type Clear struct{ geoip *GeoIP }

// Name returns the command's name.
func (*Clear) Name() string { return "geoip:clear" }

// Description describes the command.
func (*Clear) Description() string { return "Clear GeoIP cached locations." }

// Run clears the cached locations. It fails without cache tags, since it
// would have to clear the whole cache store.
func (c *Clear) Run(ctx context.Context, out *console.Console) error {
	cache := c.geoip.Cache()
	if len(cache.Tags()) == 0 {
		return errors.New("the GeoIP cache has no tags (GEOIP_CACHE_TAGS), so its locations can't be cleared without clearing the whole cache")
	}

	out.Info("Clearing cache...")
	if err := cache.Flush(ctx); err != nil {
		return err
	}
	out.Success("complete")

	return nil
}
