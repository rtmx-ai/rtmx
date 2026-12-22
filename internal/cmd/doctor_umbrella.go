package cmd

import (
	"encoding/json"
	"os"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/spf13/cobra"
)

type doctorBrokerFinding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Remedy  string `json:"remedy"`
}

type doctorBrokerSection struct {
	Status   string                `json:"status"`
	Findings []doctorBrokerFinding `json:"findings"`
}

type doctorUmbrellaReport struct {
	Status string              `json:"status"`
	MCP    doctorReport        `json:"mcp"`
	Broker doctorBrokerSection `json:"broker"`
}

func runDoctor(cmd *cobra.Command, _ []string) error {
	var changes []doctorChange
	if doctorFix {
		applied, err := applyDoctorMCPFix(cmd)
		if err != nil {
			return err
		}
		changes = applied
		if diagnoseDoctorBroker().Status != broker.HealthHealthy {
			if err := delegateDoctorBrokerRepair(cmd); err != nil {
				return err
			}
		}
	}
	mcp, err := scanDoctorMCP()
	if err != nil {
		return err
	}
	mcp.Changes = changes
	if len(changes) > 0 {
		mcp.Reload = doctorReloadNotice
	}
	brokerSection := diagnoseDoctorBroker()
	report := doctorUmbrellaReport{
		Status: "ok",
		MCP:    mcp,
		Broker: brokerSection,
	}
	if mcp.Status != "ok" || brokerSection.Status != broker.HealthHealthy {
		report.Status = "defects"
	}
	if doctorJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		printDoctorUmbrella(cmd, report)
	}
	if report.Status != "ok" {
		return NewExitError(1, "host state has defects")
	}
	return nil
}

func delegateDoctorBrokerRepair(cmd *cobra.Command) error {
	repair := &cobra.Command{Use: "repair"}
	repair.SetOut(cmd.OutOrStdout())
	repair.SetErr(cmd.ErrOrStderr())
	repair.SetIn(cmd.InOrStdin())
	oldYes := brokerYes
	if doctorYes {
		brokerYes = true
	}
	defer func() { brokerYes = oldYes }()
	return runBrokerInstall(repair, nil)
}

func diagnoseDoctorBroker() doctorBrokerSection {
	paths := broker.DefaultPackagePaths()
	root := brokerInstallRoot()
	sock := os.Getenv(envVerifierSocket)
	if sock == "" {
		sock = broker.DefaultBrokerSocket()
	}
	diag := broker.DiagnoseBroker(broker.DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: broker.SocketReachable(sock),
	})
	section := doctorBrokerSection{
		Status:   diag.Health,
		Findings: []doctorBrokerFinding{},
	}
	for _, f := range diag.Findings {
		section.Findings = append(section.Findings, doctorBrokerFinding{
			Code:    f.Code,
			Message: f.Message,
			Remedy:  f.Remedy,
		})
	}
	return section
}

func printDoctorUmbrella(cmd *cobra.Command, report doctorUmbrellaReport) {
	cmd.Printf("doctor: %s\n", report.Status)
	cmd.Println("mcp:")
	printDoctorMCP(cmd, report.MCP)
	cmd.Println("broker:")
	cmd.Printf("health: %s\n", report.Broker.Status)
	if len(report.Broker.Findings) == 0 {
		cmd.Println("no findings")
		return
	}
	for _, f := range report.Broker.Findings {
		cmd.Printf("finding: %s: %s; remedy: %s\n", f.Code, f.Message, f.Remedy)
	}
}
