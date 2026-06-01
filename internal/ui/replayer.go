package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"watchtower/internal/models"
)

// LoadHistoricalLogs reads our structured JSONL log file line by line
// and converts it back into an array of ResourceSnapshots.
func LoadHistoricalLogs(filePath string) ([]models.ResourceSnapshot, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}
	defer file.Close()

	var history []models.ResourceSnapshot
	
	// A scanner is much more memory efficient than reading the whole file into RAM at once.
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Bytes()
		
		// Skip empty lines
		if len(line) == 0 {
			continue
		}

		var snapshot models.ResourceSnapshot
		if err := json.Unmarshal(line, &snapshot); err != nil {
			// If a single line got corrupted during a crash, we skip it
			// rather than failing the whole time-travel feature.
			continue
		}
		
		history = append(history, snapshot)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading log file: %w", err)
	}

	return history, nil
}
