// Copyright (C) 2017-Present Pivotal Software, Inc. All rights reserved.
//
// This program and the accompanying materials are made available under
// the terms of the under the Apache License, Version 2.0 (the "License”);
// you may not use this file except in compliance with the License.
//
// You may obtain a copy of the License at
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//
// See the License for the specific language governing permissions and
// limitations under the License.

package integration_tests

import (
	"strings"
	"testing"
	"time"

	"database-backup-restore/runner"

	. "github.com/onsi/ginkgo/v2"

	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
	"github.com/onsi/gomega/types"
	"github.com/pivotal-cf-experimental/go-binmock"
)

func TestDatabaseBackupAndRestore(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "DatabaseBackupAndRestore Suite")
}

var compiledSDKPath string
var envVars map[string]string
var secretsDir string

var fakePgDump15 *binmock.Mock
var fakePgDump16 *binmock.Mock
var fakePgDump17 *binmock.Mock
var fakePgDump18 *binmock.Mock
var fakePgRestore15 *binmock.Mock
var fakePgRestore16 *binmock.Mock
var fakePgRestore17 *binmock.Mock
var fakePgRestore18 *binmock.Mock
var fakePgClient *binmock.Mock
var fakeMysqlClient80 *binmock.Mock
var fakeMysqlDump80 *binmock.Mock
var fakeMysqlClient84 *binmock.Mock
var fakeMysqlDump84 *binmock.Mock
var fakeMariaDBClient *binmock.Mock
var fakeMariaDBDump *binmock.Mock

var _ = BeforeSuite(func() {
	SetDefaultEventuallyTimeout(5 * time.Second)

	var err error
	compiledSDKPath, err = gexec.Build(
		"database-backup-restore/cmd/database-backup-restore")
	Expect(err).NotTo(HaveOccurred())

	fakePgClient = binmock.NewBinMock(Fail)
	fakePgDump15 = binmock.NewBinMock(Fail)
	fakePgDump16 = binmock.NewBinMock(Fail)
	fakePgDump17 = binmock.NewBinMock(Fail)
	fakePgDump18 = binmock.NewBinMock(Fail)
	fakePgRestore15 = binmock.NewBinMock(Fail)
	fakePgRestore16 = binmock.NewBinMock(Fail)
	fakePgRestore17 = binmock.NewBinMock(Fail)
	fakePgRestore18 = binmock.NewBinMock(Fail)
	fakeMysqlDump80 = binmock.NewBinMock(Fail)
	fakeMysqlClient80 = binmock.NewBinMock(Fail)
	fakeMysqlDump84 = binmock.NewBinMock(Fail)
	fakeMysqlClient84 = binmock.NewBinMock(Fail)
	fakeMariaDBClient = binmock.NewBinMock(Fail)
	fakeMariaDBDump = binmock.NewBinMock(Fail)
})

var _ = BeforeEach(func() {
	secretsDir = GinkgoT().TempDir()
	envVars = map[string]string{
		runner.SecretsDirEnv:    secretsDir,
		"PG_CLIENT_PATH":        "non-existent",
		"PG_DUMP_15_PATH":       "non-existent",
		"PG_DUMP_16_PATH":       "non-existent",
		"PG_DUMP_17_PATH":       "non-existent",
		"PG_DUMP_18_PATH":       "non-existent",
		"PG_RESTORE_15_PATH":    "non-existent",
		"PG_RESTORE_16_PATH":    "non-existent",
		"PG_RESTORE_17_PATH":    "non-existent",
		"PG_RESTORE_18_PATH":    "non-existent",
		"MARIADB_CLIENT_PATH":   "non-existent",
		"MARIADB_DUMP_PATH":     "non-existent",
		"MYSQL_CLIENT_8_0_PATH": "non-existent",
		"MYSQL_DUMP_8_0_PATH":   "non-existent",
		"MYSQL_CLIENT_8_4_PATH": "non-existent",
		"MYSQL_DUMP_8_4_PATH":   "non-existent",
	}
})

var _ = AfterSuite(gexec.CleanupBuildArtifacts)

// The SDK has exited when these run, so the password file must be gone.
func usePassFileNotEnv() types.GomegaMatcher {
	return And(
		Not(HaveKey("PGPASSWORD")),
		HaveKeyWithValue("PGPASSFILE", And(HavePrefix(secretsDir+"/"), Not(BeAnExistingFile()))),
	)
}

func argsAfterDefaultsFile(invocation binmock.Invocation) []string {
	args := invocation.Args()
	ExpectWithOffset(1, args).NotTo(BeEmpty())
	path := strings.TrimPrefix(args[0], "--defaults-extra-file=")
	ExpectWithOffset(1, path).To(And(HavePrefix(secretsDir+"/"), Not(BeAnExistingFile())))
	return args[1:]
}
