// Command createuser adds an account. With -reset it instead sets a new password
// for an existing account, which also signs that user out and revokes their API
// tokens. It never does one when you meant the other. There is no signup page:
// this is the only way in.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	_ "github.com/joho/godotenv/autoload"
	"golang.org/x/term"

	"job-tracker/internal/auth"
	"job-tracker/internal/database"
)

func main() {
	email := flag.String("email", "", "login email (required)")
	reset := flag.Bool("reset", false, "set a new password for an existing account (signs that user out, revokes their tokens)")
	flag.Parse()
	if err := run(*email, *reset); err != nil {
		fmt.Fprintln(os.Stderr, "createuser:", err)
		os.Exit(1)
	}
}

func run(email string, reset bool) error {
	if email == "" {
		return errors.New("-email is required")
	}
	password, err := readPassword()
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.Open(ctx, database.ConfigFromEnv().DSN())
	if err != nil {
		return err
	}
	defer db.Close()
	svc := auth.New(db)
	if reset {
		if _, err := svc.ResetUser(ctx, email, password); err != nil {
			return err
		}
		fmt.Println("Password reset. That user's sessions were signed out and their API tokens revoked.")
		return nil
	}
	if _, err := svc.CreateUser(ctx, email, password); err != nil {
		if errors.Is(err, auth.ErrUserExists) {
			return fmt.Errorf("%w (nothing changed; use -reset to set a new password)", err)
		}
		return err
	}
	fmt.Println("Account created.")
	return nil
}

// readPassword prompts without echo on a terminal, else reads a line of stdin.
// There is no flag for it, which would leave it in shell history.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return firstLine(os.Stdin)
	}
	fmt.Fprint(os.Stderr, "Password: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

func firstLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
