package db

import (
	"context"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/db/gen"
)

// MockQuerier is an in-memory test double of gen.Querier for deterministic unit testing.
type MockQuerier struct {
	CreateUserFunc                    func(ctx context.Context, arg gen.CreateUserParams) (gen.User, error)
	GetUserByIDFunc                   func(ctx context.Context, id uuid.UUID) (gen.User, error)
	GetUserByGithubIDFunc             func(ctx context.Context, githubID string) (gen.User, error)
	ListUsersFunc                     func(ctx context.Context) ([]gen.User, error)
	CountUsersFunc                    func(ctx context.Context) (int64, error)
	UpdateUserRoleFunc                func(ctx context.Context, arg gen.UpdateUserRoleParams) (gen.User, error)
	UpdateUserProfileFunc             func(ctx context.Context, arg gen.UpdateUserProfileParams) (gen.User, error)
	CreateCredentialFunc              func(ctx context.Context, arg gen.CreateCredentialParams) (gen.Credential, error)
	GetCredentialByIDFunc             func(ctx context.Context, id uuid.UUID) (gen.Credential, error)
	GetUserCredentialByProviderFunc   func(ctx context.Context, arg gen.GetUserCredentialByProviderParams) (gen.Credential, error)
	GetSystemCredentialByProviderFunc func(ctx context.Context, provider string) (gen.Credential, error)
	ListCredentialsByUserFunc         func(ctx context.Context, userID *uuid.UUID) ([]gen.Credential, error)
	ListSystemCredentialsFunc         func(ctx context.Context) ([]gen.Credential, error)
	DeleteCredentialFunc              func(ctx context.Context, id uuid.UUID) error
	CreateTaskFunc                    func(ctx context.Context, arg gen.CreateTaskParams) (gen.Task, error)
	GetTaskByIDFunc                   func(ctx context.Context, id uuid.UUID) (gen.Task, error)
	ListTasksFunc                     func(ctx context.Context, arg gen.ListTasksParams) ([]gen.Task, error)
	ListTasksByUserFunc               func(ctx context.Context, arg gen.ListTasksByUserParams) ([]gen.Task, error)
	UpdateTaskStatusFunc              func(ctx context.Context, arg gen.UpdateTaskStatusParams) (gen.Task, error)
	DeleteTaskFunc                    func(ctx context.Context, id uuid.UUID) error
	CreateExecutionFunc               func(ctx context.Context, arg gen.CreateExecutionParams) (gen.Execution, error)
	GetExecutionByIDFunc              func(ctx context.Context, id uuid.UUID) (gen.Execution, error)
	ListExecutionsFunc                func(ctx context.Context, arg gen.ListExecutionsParams) ([]gen.Execution, error)
	ListExecutionsByTaskFunc          func(ctx context.Context, taskID uuid.UUID) ([]gen.Execution, error)
	CancelExecutionFunc               func(ctx context.Context, arg gen.CancelExecutionParams) (gen.Execution, error)
	UpdateExecutionStatusFunc         func(ctx context.Context, arg gen.UpdateExecutionStatusParams) (gen.Execution, error)
	StartExecutionFunc                func(ctx context.Context, id uuid.UUID) (gen.Execution, error)
	UpdateExecutionCurrentStepFunc    func(ctx context.Context, arg gen.UpdateExecutionCurrentStepParams) (gen.Execution, error)
	SetExecutionSandboxIDFunc         func(ctx context.Context, arg SetExecutionSandboxIDParamsWrapper) (gen.Execution, error)
	CompleteExecutionFunc             func(ctx context.Context, arg gen.CompleteExecutionParams) (gen.Execution, error)
	CreateExecutionStepFunc           func(ctx context.Context, arg gen.CreateExecutionStepParams) (gen.ExecutionStep, error)
	GetExecutionStepByIDFunc          func(ctx context.Context, id uuid.UUID) (gen.ExecutionStep, error)
	ListStepsByExecutionFunc          func(ctx context.Context, executionID uuid.UUID) ([]gen.ExecutionStep, error)
	StartExecutionStepFunc            func(ctx context.Context, id uuid.UUID) (gen.ExecutionStep, error)
	CompleteExecutionStepFunc         func(ctx context.Context, arg gen.CompleteExecutionStepParams) (gen.ExecutionStep, error)
	CreateArtifactFunc                func(ctx context.Context, arg gen.CreateArtifactParams) (gen.Artifact, error)
	GetArtifactByIDFunc               func(ctx context.Context, id uuid.UUID) (gen.Artifact, error)
	ListArtifactsByExecutionFunc      func(ctx context.Context, executionID uuid.UUID) ([]gen.Artifact, error)
	ListArtifactsByStepFunc           func(ctx context.Context, stepID *uuid.UUID) ([]gen.Artifact, error)
}

type SetExecutionSandboxIDParamsWrapper = gen.SetExecutionSandboxIDParams

var _ gen.Querier = (*MockQuerier)(nil)

func (m *MockQuerier) CreateUser(ctx context.Context, arg gen.CreateUserParams) (gen.User, error) {
	if m.CreateUserFunc != nil {
		return m.CreateUserFunc(ctx, arg)
	}
	return gen.User{}, nil
}

func (m *MockQuerier) GetUserByID(ctx context.Context, id uuid.UUID) (gen.User, error) {
	if m.GetUserByIDFunc != nil {
		return m.GetUserByIDFunc(ctx, id)
	}
	return gen.User{}, nil
}

func (m *MockQuerier) GetUserByGithubID(ctx context.Context, githubID string) (gen.User, error) {
	if m.GetUserByGithubIDFunc != nil {
		return m.GetUserByGithubIDFunc(ctx, githubID)
	}
	return gen.User{}, nil
}

func (m *MockQuerier) ListUsers(ctx context.Context) ([]gen.User, error) {
	if m.ListUsersFunc != nil {
		return m.ListUsersFunc(ctx)
	}
	return nil, nil
}

func (m *MockQuerier) UpdateUserRole(ctx context.Context, arg gen.UpdateUserRoleParams) (gen.User, error) {
	if m.UpdateUserRoleFunc != nil {
		return m.UpdateUserRoleFunc(ctx, arg)
	}
	return gen.User{}, nil
}

func (m *MockQuerier) UpdateUserProfile(ctx context.Context, arg gen.UpdateUserProfileParams) (gen.User, error) {
	if m.UpdateUserProfileFunc != nil {
		return m.UpdateUserProfileFunc(ctx, arg)
	}
	return gen.User{}, nil
}

func (m *MockQuerier) CountUsers(ctx context.Context) (int64, error) {
	if m.CountUsersFunc != nil {
		return m.CountUsersFunc(ctx)
	}
	return 0, nil
}

func (m *MockQuerier) CreateCredential(ctx context.Context, arg gen.CreateCredentialParams) (gen.Credential, error) {
	if m.CreateCredentialFunc != nil {
		return m.CreateCredentialFunc(ctx, arg)
	}
	return gen.Credential{}, nil
}

func (m *MockQuerier) GetCredentialByID(ctx context.Context, id uuid.UUID) (gen.Credential, error) {
	if m.GetCredentialByIDFunc != nil {
		return m.GetCredentialByIDFunc(ctx, id)
	}
	return gen.Credential{}, nil
}

func (m *MockQuerier) GetUserCredentialByProvider(ctx context.Context, arg gen.GetUserCredentialByProviderParams) (gen.Credential, error) {
	if m.GetUserCredentialByProviderFunc != nil {
		return m.GetUserCredentialByProviderFunc(ctx, arg)
	}
	return gen.Credential{}, nil
}

func (m *MockQuerier) GetSystemCredentialByProvider(ctx context.Context, provider string) (gen.Credential, error) {
	if m.GetSystemCredentialByProviderFunc != nil {
		return m.GetSystemCredentialByProviderFunc(ctx, provider)
	}
	return gen.Credential{}, nil
}

func (m *MockQuerier) ListCredentialsByUser(ctx context.Context, userID *uuid.UUID) ([]gen.Credential, error) {
	if m.ListCredentialsByUserFunc != nil {
		return m.ListCredentialsByUserFunc(ctx, userID)
	}
	return nil, nil
}

func (m *MockQuerier) ListSystemCredentials(ctx context.Context) ([]gen.Credential, error) {
	if m.ListSystemCredentialsFunc != nil {
		return m.ListSystemCredentialsFunc(ctx)
	}
	return nil, nil
}

func (m *MockQuerier) DeleteCredential(ctx context.Context, id uuid.UUID) error {
	if m.DeleteCredentialFunc != nil {
		return m.DeleteCredentialFunc(ctx, id)
	}
	return nil
}

func (m *MockQuerier) CreateTask(ctx context.Context, arg gen.CreateTaskParams) (gen.Task, error) {
	if m.CreateTaskFunc != nil {
		return m.CreateTaskFunc(ctx, arg)
	}
	return gen.Task{}, nil
}

func (m *MockQuerier) GetTaskByID(ctx context.Context, id uuid.UUID) (gen.Task, error) {
	if m.GetTaskByIDFunc != nil {
		return m.GetTaskByIDFunc(ctx, id)
	}
	return gen.Task{}, nil
}

func (m *MockQuerier) ListTasks(ctx context.Context, arg gen.ListTasksParams) ([]gen.Task, error) {
	if m.ListTasksFunc != nil {
		return m.ListTasksFunc(ctx, arg)
	}
	return nil, nil
}

func (m *MockQuerier) ListTasksByUser(ctx context.Context, arg gen.ListTasksByUserParams) ([]gen.Task, error) {
	if m.ListTasksByUserFunc != nil {
		return m.ListTasksByUserFunc(ctx, arg)
	}
	return nil, nil
}

func (m *MockQuerier) UpdateTaskStatus(ctx context.Context, arg gen.UpdateTaskStatusParams) (gen.Task, error) {
	if m.UpdateTaskStatusFunc != nil {
		return m.UpdateTaskStatusFunc(ctx, arg)
	}
	return gen.Task{}, nil
}

func (m *MockQuerier) DeleteTask(ctx context.Context, id uuid.UUID) error {
	if m.DeleteTaskFunc != nil {
		return m.DeleteTaskFunc(ctx, id)
	}
	return nil
}

func (m *MockQuerier) CreateExecution(ctx context.Context, arg gen.CreateExecutionParams) (gen.Execution, error) {
	if m.CreateExecutionFunc != nil {
		return m.CreateExecutionFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) GetExecutionByID(ctx context.Context, id uuid.UUID) (gen.Execution, error) {
	if m.GetExecutionByIDFunc != nil {
		return m.GetExecutionByIDFunc(ctx, id)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) ListExecutions(ctx context.Context, arg gen.ListExecutionsParams) ([]gen.Execution, error) {
	if m.ListExecutionsFunc != nil {
		return m.ListExecutionsFunc(ctx, arg)
	}
	return nil, nil
}

func (m *MockQuerier) ListExecutionsByTask(ctx context.Context, taskID uuid.UUID) ([]gen.Execution, error) {
	if m.ListExecutionsByTaskFunc != nil {
		return m.ListExecutionsByTaskFunc(ctx, taskID)
	}
	return nil, nil
}

func (m *MockQuerier) CancelExecution(ctx context.Context, arg gen.CancelExecutionParams) (gen.Execution, error) {
	if m.CancelExecutionFunc != nil {
		return m.CancelExecutionFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) UpdateExecutionStatus(ctx context.Context, arg gen.UpdateExecutionStatusParams) (gen.Execution, error) {
	if m.UpdateExecutionStatusFunc != nil {
		return m.UpdateExecutionStatusFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) StartExecution(ctx context.Context, id uuid.UUID) (gen.Execution, error) {
	if m.StartExecutionFunc != nil {
		return m.StartExecutionFunc(ctx, id)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) UpdateExecutionCurrentStep(ctx context.Context, arg gen.UpdateExecutionCurrentStepParams) (gen.Execution, error) {
	if m.UpdateExecutionCurrentStepFunc != nil {
		return m.UpdateExecutionCurrentStepFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) SetExecutionSandboxID(ctx context.Context, arg gen.SetExecutionSandboxIDParams) (gen.Execution, error) {
	if m.SetExecutionSandboxIDFunc != nil {
		return m.SetExecutionSandboxIDFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) CompleteExecution(ctx context.Context, arg gen.CompleteExecutionParams) (gen.Execution, error) {
	if m.CompleteExecutionFunc != nil {
		return m.CompleteExecutionFunc(ctx, arg)
	}
	return gen.Execution{}, nil
}

func (m *MockQuerier) CreateExecutionStep(ctx context.Context, arg gen.CreateExecutionStepParams) (gen.ExecutionStep, error) {
	if m.CreateExecutionStepFunc != nil {
		return m.CreateExecutionStepFunc(ctx, arg)
	}
	return gen.ExecutionStep{}, nil
}

func (m *MockQuerier) GetExecutionStepByID(ctx context.Context, id uuid.UUID) (gen.ExecutionStep, error) {
	if m.GetExecutionStepByIDFunc != nil {
		return m.GetExecutionStepByIDFunc(ctx, id)
	}
	return gen.ExecutionStep{}, nil
}

func (m *MockQuerier) ListStepsByExecution(ctx context.Context, executionID uuid.UUID) ([]gen.ExecutionStep, error) {
	if m.ListStepsByExecutionFunc != nil {
		return m.ListStepsByExecutionFunc(ctx, executionID)
	}
	return nil, nil
}

func (m *MockQuerier) StartExecutionStep(ctx context.Context, id uuid.UUID) (gen.ExecutionStep, error) {
	if m.StartExecutionStepFunc != nil {
		return m.StartExecutionStepFunc(ctx, id)
	}
	return gen.ExecutionStep{}, nil
}

func (m *MockQuerier) CompleteExecutionStep(ctx context.Context, arg gen.CompleteExecutionStepParams) (gen.ExecutionStep, error) {
	if m.CompleteExecutionStepFunc != nil {
		return m.CompleteExecutionStepFunc(ctx, arg)
	}
	return gen.ExecutionStep{}, nil
}

func (m *MockQuerier) CreateArtifact(ctx context.Context, arg gen.CreateArtifactParams) (gen.Artifact, error) {
	if m.CreateArtifactFunc != nil {
		return m.CreateArtifactFunc(ctx, arg)
	}
	return gen.Artifact{}, nil
}

func (m *MockQuerier) GetArtifactByID(ctx context.Context, id uuid.UUID) (gen.Artifact, error) {
	if m.GetArtifactByIDFunc != nil {
		return m.GetArtifactByIDFunc(ctx, id)
	}
	return gen.Artifact{}, nil
}

func (m *MockQuerier) ListArtifactsByExecution(ctx context.Context, executionID uuid.UUID) ([]gen.Artifact, error) {
	if m.ListArtifactsByExecutionFunc != nil {
		return m.ListArtifactsByExecutionFunc(ctx, executionID)
	}
	return nil, nil
}

func (m *MockQuerier) ListArtifactsByStep(ctx context.Context, stepID *uuid.UUID) ([]gen.Artifact, error) {
	if m.ListArtifactsByStepFunc != nil {
		return m.ListArtifactsByStepFunc(ctx, stepID)
	}
	return nil, nil
}
