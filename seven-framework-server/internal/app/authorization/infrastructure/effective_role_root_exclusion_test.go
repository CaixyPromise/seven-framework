package infrastructure

import (
	"context"
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/authorization/domain"
	userfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/user/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
)

func TestListEffectiveRoleIDsExcludesAuthorizationRootFromPostInheritance(t *testing.T) {
	rawDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer rawDB.Close()
	repo := &Repository{db: sqlx.NewDb(rawDB, "mysql"), users: postAuthorizationContext{}}
	mock.ExpectQuery(`(?s)SELECT sur\.roleId.*sys_user_role`).
		WithArgs(int64(1001), authorizationSetQueryMaxIDs+1).
		WillReturnRows(sqlmock.NewRows([]string{"roleId"}).AddRow(int64(2)))
	mock.ExpectQuery(`(?s)SELECT spr\.roleId.*sys_post_role.*COALESCE\(sr\.systemKey, ''\) <> \?`).
		WithArgs(int64(7), domain.AuthorizationRootSystemKey, authorizationSetQueryMaxIDs).
		WillReturnRows(sqlmock.NewRows([]string{"roleId"}).AddRow(int64(3)))

	roleIDs, err := repo.listEffectiveRoleIDs(context.Background(), 1001)
	if err != nil {
		t.Fatalf("list effective roles: %v", err)
	}
	if len(roleIDs) != 2 || roleIDs[0] != 2 || roleIDs[1] != 3 {
		t.Fatalf("unexpected effective role ids: %#v", roleIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

type postAuthorizationContext struct {
	userfacade.AuthorizationContextFacade
}

func (postAuthorizationContext) ListAuthorizationPosts(context.Context, int64) ([]userfacade.AuthorizationPostRecord, error) {
	return []userfacade.AuthorizationPostRecord{{PostID: 7}}, nil
}

func TestRoleSnapshotNeverSharesAcrossSubjectsOrTransactions(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db := sqlx.NewDb(raw, "mysql")
	repo := &Repository{db: db}
	tx := store.NewSQLXTransactor(db)
	for _, role := range []int64{3, 4} {
		mock.ExpectBegin()
		for _, uid := range []int64{1001, 1002} {
			mock.ExpectQuery(`(?s)SELECT sur\.roleId.*sys_user_role`).WithArgs(uid, authorizationSetQueryMaxIDs+1).WillReturnRows(sqlmock.NewRows([]string{"roleId"}).AddRow(role + uid))
		}
		mock.ExpectCommit()
		err = tx.WithinReadOnlySnapshot(t.Context(), func(ctx context.Context) error {
			ctx = repo.WithRoleSnapshot(ctx, 1001)
			for _, uid := range []int64{1001, 1001, 1002, 1001} {
				roles, e := repo.listEffectiveRoleIDs(ctx, uid)
				if e != nil {
					return e
				}
				if len(roles) != 1 || roles[0] != role+uid {
					t.Fatal("wrong role snapshot")
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type countedPosts struct {
	postAuthorizationContext
	reads int
}

func (c *countedPosts) ListAuthorizationPosts(ctx context.Context, id int64) ([]userfacade.AuthorizationPostRecord, error) {
	c.reads++
	return []userfacade.AuthorizationPostRecord{{PostID: id}}, nil
}

func TestInheritedRolesSharePostsOnlyWithinSubjectSnapshot(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db := sqlx.NewDb(raw, "mysql")
	posts := &countedPosts{}
	repo := &Repository{db: db, users: posts}
	tx := store.NewSQLXTransactor(db)
	for range 2 {
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT sur.roleId").WillReturnRows(sqlmock.NewRows([]string{"roleId"}))
		mock.ExpectQuery("SELECT spr.roleId").WillReturnRows(sqlmock.NewRows([]string{"roleId"}).AddRow(5))
		mock.ExpectCommit()
		err = tx.WithinReadOnlySnapshot(t.Context(), func(ctx context.Context) error {
			ctx = repo.WithRoleSnapshot(ctx, 1001)
			ids, e := repo.listEffectiveRoleIDs(ctx, 1001)
			if e != nil || len(ids) != 1 || ids[0] != 5 {
				t.Fatal("inherited role missing", e)
			}
			for _, uid := range []int64{1001, 1002, 1001} {
				p, e := repo.ListUserPosts(ctx, uid)
				if e != nil || len(p) != 1 || p[0].PostID != uid {
					t.Fatal("post crossed users", e)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if posts.reads != 4 {
		t.Fatalf("expected 2 subjects in 2 transactions, got %d reads", posts.reads)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
