package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/viper"
)

func buildFqdn(userAndHost string) (string, string) {
	var (
		domain string
		err    error
		fqdn   string
		host   string
		ip     net.IP
		parts  []string
		user   string
	)

	// Handle splitting user and host if an alternate username is supplied
	// Users are expected with the standard <user>@<host> format
	parts = strings.Split(userAndHost, "@")
	if len(parts) > 2 {
		log.Fatalf("Invalid user and host combination: %s", userAndHost)
	} else if len(parts) == 2 {
		user = parts[0]
		host = parts[1]
	} else {
		host = parts[0]
	}

	ip = net.ParseIP(host)
	if ip != nil {
		if config.dryRun {
			fmt.Printf("%s is a valid IP address\n\n", host)
		}
		return user, ip.String()
	} else if config.dryRun {
		fmt.Printf("%s is not a valid IP Address\n", host)
	}

	// Check static host bindings from the config file before falling back to DNS. Try the
	// host as given first, then attempt FQDN completion against the domain list.
	if staticIp, ok := lookupStaticHost(host); ok {
		if config.dryRun {
			fmt.Printf("%s matched static host entry -> %s\n\n", host, staticIp)
		}
		return user, staticIp
	}
	for _, domain = range config.domains {
		fqdn = host + "." + domain
		if staticIp, ok := lookupStaticHost(fqdn); ok {
			if config.dryRun {
				fmt.Printf("%s matched static host entry -> %s\n\n", fqdn, staticIp)
			}
			return user, staticIp
		}
	}
	if config.dryRun {
		fmt.Printf("%s has no static host entry\n", host)
	}

	// If we are confident the host is not an FQDN skip this test. This is mainly needed on
	// WSL because it handles DNS in very strange ways. It also improves performance in cases
	// where mDNS is in use. This optimization only works reliably with public DNS servers.
	// If using a private DNS server that contains records that are just the host portion
	// of the FQDN, then this optimization will make it impossible to resolve those.
	if strings.ContainsRune(host, '.') {
		_, err = net.DefaultResolver.LookupIP(context.Background(), "ip4", host)
		if err == nil {
			if config.dryRun {
				fmt.Printf("%s is a valid FQDN\n\n", host)
			}
			return user, host
		} else if config.dryRun {
			fmt.Printf("%s is not a valid FQDN (%s)\n", host, err)
		}
	}

	if len(config.domains) < 1 {
		fmt.Println("No domains found for FQDN autocompletion")
		return user, ""
	}

	if config.dryRun {
		fmt.Println("Attempting to build FQDN from domain list:")
	}
	for _, domain = range config.domains {
		fqdn = host + "." + domain
		_, err = net.DefaultResolver.LookupIP(context.Background(), "ip4", fqdn)
		if err == nil {
			if config.dryRun {
				fmt.Printf("  %s is a valid FQDN\n\n", fqdn)
			}
			return user, fqdn
		} else if config.dryRun {
			fmt.Printf("  %s is not a valid FQDN (%s)\n", fqdn, err)
		}
	}

	return user, ""
}

func lookupStaticHost(name string) (string, bool) {
	ip, ok := config.hosts[strings.ToLower(name)]
	return ip, ok
}

func buildSshArgs(user, fqdn string) ([]string, error) {
	var (
		jumphost string
		jumpuser string
		sshArgs  = []string{"ssh"}
	)

	if user != "" {
		sshArgs = append(sshArgs, user+"@"+fqdn)
	} else {
		sshArgs = append(sshArgs, fqdn)
	}

	// User supplied SSH options go first. For most options ssh uses the first value it
	// obtains, so placing these ahead of SSM's generated flags (-p, -J, -D, etc.) lets the
	// user override them
	for _, opt := range config.sshOptions {
		sshArgs = append(sshArgs, "-o", opt)
	}

	sshArgs = append(sshArgs, "-p", strconv.Itoa(config.port))

	// Debug verbosity caps at 3 since that's all OpenSSH supports
	if config.debugLvl > 0 {
		sshArgs = append(sshArgs, "-"+strings.Repeat("v", min(config.debugLvl, 3)))
	}

	if config.jump || config.jumphost != viper.GetString("flags.jumphost") {
		jumpuser, jumphost = buildFqdn(config.jumphost)
		if jumphost == "" {
			return nil, errors.New(fmt.Sprintf("Failed to find valid FQDN for jumphost %s\n", config.jumphost))
		}
		if jumpuser != "" {
			sshArgs = append(sshArgs, "-J", jumpuser+"@"+jumphost)
		} else {
			sshArgs = append(sshArgs, "-J", jumphost)
		}
	} else if config.sshpass && user == "" {
		sshArgs = append([]string{"sshpass", "-e"}, sshArgs...)
	}

	if config.remoteCmd != "" {
		sshArgs = append(sshArgs, config.remoteCmd)
	} else if config.tunnel {
		sshArgs = append(sshArgs, "-D", strconv.Itoa(config.tunnelPort))
	}

	return sshArgs, nil
}

func ssm(host string) error {
	var (
		err      error
		fqdn     string
		shellCmd *exec.Cmd
		sshArgs  []string
		user     string
	)

	user, fqdn = buildFqdn(host)
	if fqdn == "" {
		return errors.New(fmt.Sprintf("Failed to find valid FQDN for %s", host))
	}

	sshArgs, err = buildSshArgs(user, fqdn)
	if err != nil {
		return err
	}

	if config.dryRun {
		// Quote arguments containing whitespace so the printed command can be copy/pasted
		displayArgs := make([]string, len(sshArgs))
		for i, arg := range sshArgs {
			if strings.ContainsAny(arg, " \t\n") {
				arg = strconv.Quote(arg)
			}
			displayArgs[i] = arg
		}
		fmt.Printf("Generated SSH command: \n  %s\n", strings.Join(displayArgs, " "))
	} else {
		shellCmd = exec.Command(sshArgs[0], sshArgs[1:]...)

		shellCmd.Stdin = os.Stdin
		shellCmd.Stdout = os.Stdout
		shellCmd.Stderr = os.Stderr

		err = shellCmd.Start()
		if err != nil {
			return err
		}

		err = shellCmd.Wait()
		if err != nil {
			return err
		}
	}

	return nil
}
