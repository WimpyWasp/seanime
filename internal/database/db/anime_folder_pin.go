package db

import (
	"errors"
	"seanime/internal/database/models"
	"seanime/internal/util"

	"gorm.io/gorm"
)

// GetAnimeFolderPins returns all folder pins.
func (db *Database) GetAnimeFolderPins() ([]*models.AnimeFolderPin, error) {
	var ret []*models.AnimeFolderPin
	if err := db.Gorm().Find(&ret).Error; err != nil {
		return nil, err
	}
	return ret, nil
}

// GetAnimeFolderPin returns the pin of a media, or nil when it has none.
func (db *Database) GetAnimeFolderPin(mediaId int) (*models.AnimeFolderPin, error) {
	var ret models.AnimeFolderPin
	if err := db.Gorm().Where("media_id = ?", mediaId).First(&ret).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ret, nil
}

// SaveAnimeFolderPin stores the pin of a media.
// A folder belongs to one media only, so a previous pin on the same folder is removed.
func (db *Database) SaveAnimeFolderPin(mediaId int, path string) (*models.AnimeFolderPin, error) {
	canonicalPath := util.CanonicalPath(path)
	pin := &models.AnimeFolderPin{MediaId: mediaId, Path: path}
	err := db.Gorm().Transaction(func(tx *gorm.DB) error {
		var existing []*models.AnimeFolderPin
		if err := tx.Find(&existing).Error; err != nil {
			return err
		}
		for _, other := range existing {
			if other.MediaId == mediaId || util.IsSameDir(util.CanonicalPath(other.Path), canonicalPath) {
				if err := tx.Delete(&models.AnimeFolderPin{}, other.ID).Error; err != nil {
					return err
				}
			}
		}
		return tx.Create(pin).Error
	})
	if err != nil {
		return nil, err
	}
	return pin, nil
}

// DeleteAnimeFolderPin removes the pin of a media.
func (db *Database) DeleteAnimeFolderPin(mediaId int) error {
	return db.Gorm().Where("media_id = ?", mediaId).Delete(&models.AnimeFolderPin{}).Error
}
