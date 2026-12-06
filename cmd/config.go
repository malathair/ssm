package cmd

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var config RuntimeConfig

type RuntimeConfig struct {
	remoteCmd  string
	debugLvl   int
	domains    []string
	dryRun     bool
	hosts      map[string]string
	jump       bool
	jumphost   string
	port       int
	sshOptions []string
	sshpass    bool
	tunnel     bool
	tunnelPort int
}

func loadConfig() {
	// Set config paths
	viper.AddConfigPath(".")
	if runtime.GOOS == "windows" {
		// Windows is weird so we'll use %USERPROFILE%
		// (possibly should be %USERPROFILE%\AppData\Local\ssm\ instead)
		homeDir, _ := os.UserHomeDir()
		viper.AddConfigPath(homeDir)
	} else {
		// Otherwise adhere to the XDG spec and use XDG_CONFIG_HOME
		configDir, _ := os.UserConfigDir()
		viper.AddConfigPath(configDir)
	}

	viper.SetConfigName("ssm.conf")
	viper.SetConfigType("toml")

	// Set some sensible default values in case loading a config fails
	viper.SetDefault("debug-level", 0)
	viper.SetDefault("domains", []string{})
	viper.SetDefault("hosts", map[string]any{})
	viper.SetDefault("sshpass", false)
	viper.SetDefault("flags.dry-run", false)
	viper.SetDefault("flags.jump", false)
	viper.SetDefault("flags.jumphost", "")
	viper.SetDefault("flags.port", 22)
	viper.SetDefault("flags.tunnel", false)
	viper.SetDefault("flags.tunnel-port", 6060)

	err := viper.ReadInConfig()
	if err != nil {
		var configFileNotFoundError viper.ConfigFileNotFoundError
		if errors.As(err, &configFileNotFoundError) {
			// Do nothing here. We'll just fall back to defaults
		} else {
			cobra.CheckErr(err)
		}
	}

	// Load defaults that don't have flags or for flags that can't bind defaults
	config.debugLvl = viper.GetInt("debug-level")
	config.domains = viper.GetStringSlice("domains")
	config.sshpass = viper.GetBool("sshpass")

	config.hosts, err = loadStaticHosts(viper.Get("hosts"))
	cobra.CheckErr(err)
}

func loadStaticHosts(raw any) (map[string]string, error) {
	hosts := make(map[string]string)

	var walk func(prefix string, value any) error
	walk = func(prefix string, value any) error {
		switch v := value.(type) {
		case nil:
			return nil
		case map[string]any:
			for key, sub := range v {
				name := key
				if prefix != "" {
					name = prefix + "." + key
				}
				if err := walk(name, sub); err != nil {
					return err
				}
			}
			return nil
		case string:
			if prefix == "" {
				return errors.New("invalid [hosts] config: expected a table of hostname = \"IP\" entries")
			}
			ip := net.ParseIP(v)
			if ip == nil {
				return fmt.Errorf("invalid IP address %q for host %q in [hosts] config", v, prefix)
			}
			hosts[strings.ToLower(prefix)] = ip.String()
			return nil
		default:
			if prefix == "" {
				return errors.New("invalid [hosts] config: expected a table of hostname = \"IP\" entries")
			}
			return fmt.Errorf("invalid value %v for host %q in [hosts] config: expected an IP address string", v, prefix)
		}
	}

	if err := walk("", raw); err != nil {
		return nil, err
	}

	return hosts, nil
}

func printConfig() {
	writer := tabwriter.NewWriter(os.Stdout, 0, 2, 4, ' ', 0)

	{
		fmt.Println()
		fmt.Fprintf(writer, "Parameter\tValue\n")
		fmt.Fprintf(writer, "---------\t-----\n")

		fmt.Fprintf(writer, "Debug Level\t%v\n", config.debugLvl)
		fmt.Fprintf(writer, "Domains\t%v\n", config.domains)
		fmt.Fprintf(writer, "DryRun\t%v\n", config.dryRun)
		fmt.Fprintf(writer, "Hosts\t%v\n", config.hosts)
		fmt.Fprintf(writer, "Jump\t%v\n", config.jump)
		fmt.Fprintf(writer, "Jumphost\t%v\n", config.jumphost)
		fmt.Fprintf(writer, "Port\t%v\n", config.port)
		fmt.Fprintf(writer, "Remote Cmd\t%v\n", config.remoteCmd)
		fmt.Fprintf(writer, "SSH Options\t%q\n", config.sshOptions)
		fmt.Fprintf(writer, "Sshpass\t%v\n", config.sshpass)
		fmt.Fprintf(writer, "Tunnel\t%v\n", config.tunnel)
		fmt.Fprintf(writer, "Tunnel Port\t%v\n", config.tunnelPort)
	}

	writer.Flush()

	fmt.Println()
}
