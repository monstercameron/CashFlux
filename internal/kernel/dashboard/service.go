// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the dashboard area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) RemindToConfirm(ctx context.Context, reminder Reminder) (Reminded, error) {
	var taskID string
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "dashboard.remindToConfirm", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		title := strings.TrimSpace(reminder.Title)
		if reminder.ID == "" || title == "" {
			return invalid("reminder", ProblemReminder)
		}
		tasks, err := kernel.List(tx, kernel.Tasks)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.ID == reminder.ID || task.Source == domain.SourceNudge && task.Status == domain.StatusOpen && task.Title == title {
				taskID = task.ID
				return nil
			}
		}
		taskID = reminder.ID
		return kernel.Put(tx, kernel.Tasks, domain.Task{
			ID: reminder.ID, Title: title, Status: domain.StatusOpen,
			Priority: domain.PriorityMedium, Source: domain.SourceNudge,
		})
	}})
	if err != nil {
		return Reminded{}, err
	}
	return Reminded{Receipt: receipt, TaskID: taskID}, nil
}

func (s service) DismissUnconfirmed(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.dismissUnconfirmed", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx, tx.Now(), tx.Today(), View{})
		if err != nil {
			return err
		}
		accounts, err := f.unconfirmedAccounts()
		if err != nil || len(accounts) == 0 {
			return err
		}
		dismissed, err := stored[freshness.Dismissals](tx, keyDismissals)
		if err != nil {
			return err
		}
		return store(tx, keyDismissals, dismissed.Dismiss(accounts, tx.Now()))
	}})
}

func (s service) DismissSetup(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.dismissSetup", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, keySetupDismissed, "1")
	}})
}
