package config

import (
	"bufio"
	"os"
	"strings"
)

// LoadDotEnv carga en el entorno del proceso el primer archivo existente de paths.
// Es una comodidad para desarrollo: permite que `go run` y `go test` encuentren las
// variables del .env del repositorio sin exportarlas a mano en la consola.
//
// Las variables ya definidas en el entorno tienen prioridad (nunca se sobreescriben),
// así que en CI basta con exportar las variables del workflow.
// Devuelve la ruta del archivo cargado, o una cadena vacía si no había ninguno.
func LoadDotEnv(paths ...string) (string, error) {
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		err = parseDotEnv(f)
		closeErr := f.Close()
		if err != nil {
			return path, err
		}
		if closeErr != nil {
			return path, closeErr
		}
		return path, nil
	}
	return "", nil
}

func parseDotEnv(f *os.File) error {
	scanner := bufio.NewScanner(f)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		text = strings.TrimPrefix(text, "export ")
		key, value, ok := strings.Cut(text, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = unquote(strings.TrimSpace(value))
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

// unquote quita las comillas envolventes; solo dentro de comillas se conservan
// los caracteres # y los espacios.
func unquote(v string) string {
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	// Comentario al final de un valor sin comillas.
	if i := strings.Index(v, " #"); i >= 0 {
		return strings.TrimSpace(v[:i])
	}
	return v
}
